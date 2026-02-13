package sandbox

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/remotecommand"
)

// K8sClient manages Kubernetes resources for sandboxes
type K8sClient struct {
	clientset    *kubernetes.Clientset
	restConfig   *rest.Config
	namespace    string
	runtimeClass string
	config       *K8sConfig
}

// K8sConfig holds configuration for K8s sandbox
type K8sConfig struct {
	Namespace        string
	RuntimeClass     string // "kata" for Kata Containers
	DefaultImage     string // runtime container image
	AgentWorkerImage string // agent-worker sidecar image
	CPULimit         string
	MemoryLimit      string
	StorageLimit     string
	Labels           map[string]string
}

// DefaultK8sConfig returns default configuration
func DefaultK8sConfig() *K8sConfig {
	return &K8sConfig{
		Namespace:        "agent-sandbox",
		RuntimeClass:     "kata", // Kata Containers with Firecracker
		DefaultImage:     "ghcr.io/agent-sandbox/agent-runtime:latest",
		AgentWorkerImage: "agent-worker:latest",
		CPULimit:         "2",
		MemoryLimit:      "1Gi",
		StorageLimit:     "5Gi",
		Labels: map[string]string{
			"app.kubernetes.io/managed-by": "agent-sandbox-platform",
		},
	}
}

// NewK8sClient creates a new Kubernetes client
func NewK8sClient(config *K8sConfig) (*K8sClient, error) {
	if config == nil {
		config = DefaultK8sConfig()
	}

	// Try in-cluster config first
	restConfig, err := rest.InClusterConfig()
	if err != nil {
		// Fall back to kubeconfig
		loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
		configOverrides := &clientcmd.ConfigOverrides{}
		kubeConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)
		restConfig, err = kubeConfig.ClientConfig()
		if err != nil {
			return nil, fmt.Errorf("failed to get kubernetes config: %w", err)
		}
	}

	clientset, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create kubernetes client: %w", err)
	}

	return &K8sClient{
		clientset:    clientset,
		restConfig:   restConfig,
		namespace:    config.Namespace,
		runtimeClass: config.RuntimeClass,
		config:       config,
	}, nil
}

// PodResourceOpts holds per-sandbox resource limits
type PodResourceOpts struct {
	CPULimit     string // e.g. "1", "2"
	MemoryLimit  string // e.g. "512Mi", "1Gi"
	StorageLimit string // e.g. "1Gi", "5Gi"
}

// CreateSandboxPod creates a new Pod for a sandbox with a sidecar agent-worker.
// The pod contains two containers:
//   - agent-worker: runs the ReAct loop, LLM calls, and local tool execution
//   - runtime: sleep infinity, used for user terminal access and web server hosting
//
// Both containers share the /workspace volume.
func (k *K8sClient) CreateSandboxPod(ctx context.Context, sandboxID string, agentID string, env map[string]string, resOpts *PodResourceOpts) error {
	// Build environment variables (shared between containers)
	envVars := []corev1.EnvVar{
		{Name: "SANDBOX_ID", Value: sandboxID},
		{Name: "AGENT_ID", Value: agentID},
	}
	for key, value := range env {
		envVars = append(envVars, corev1.EnvVar{Name: key, Value: value})
	}

	// agent-worker specific env vars
	workerEnvVars := append([]corev1.EnvVar{
		{Name: "AGENT_WORKER_PORT", Value: "9090"},
		{Name: "AGENT_WORKER_WORKDIR", Value: "/workspace"},
	}, envVars...)

	// Build labels
	labels := map[string]string{
		"app":        "agent-sandbox",
		"sandbox-id": sandboxID,
		"agent-id":   agentID,
	}
	for key, value := range k.config.Labels {
		labels[key] = value
	}

	// Determine agent-worker image
	workerImage := k.config.AgentWorkerImage
	if workerImage == "" {
		workerImage = "agent-worker:latest"
	}

	// Security: prevent sandbox pods from accessing K8s API
	disableServiceAccount := false

	// Create Pod spec with sidecar pattern
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      k.podName(sandboxID),
			Namespace: k.namespace,
			Labels:    labels,
		},
		Spec: corev1.PodSpec{
			RestartPolicy:                corev1.RestartPolicyAlways,
			AutomountServiceAccountToken: &disableServiceAccount,
			// Pod-level security context
			// The sandbox pod IS the isolation boundary. Inside it, the agent needs
			// sufficient permissions to install packages, run services, etc.
			// Isolation is enforced at the pod/namespace level, not inside the container.
			SecurityContext: &corev1.PodSecurityContext{
				// Start as sandbox user (UID 1000), but allow privilege escalation via sudo
				RunAsUser:  int64Ptr(1000),
				RunAsGroup: int64Ptr(1000),
				FSGroup:    int64Ptr(1000),
				// RunAsNonRoot intentionally omitted: sudo needs to escalate to root
			},
			Containers: []corev1.Container{
				// Sidecar: agent-worker (ReAct loop + LLM + tool execution)
				{
					Name:            "agent-worker",
					Image:           workerImage,
					ImagePullPolicy: corev1.PullIfNotPresent,
					Ports: []corev1.ContainerPort{
						{ContainerPort: 9090, Protocol: corev1.ProtocolTCP},
					},
					Env: workerEnvVars,
					SecurityContext: &corev1.SecurityContext{
						// Allow sudo to work (setuid bit requires privilege escalation)
						AllowPrivilegeEscalation: boolPtr(true),
						// Drop dangerous capabilities but keep enough for sudo + package management
						Capabilities: &corev1.Capabilities{
							Drop: []corev1.Capability{
								"NET_RAW",    // Prevent raw socket attacks
								"SYS_ADMIN",  // Prevent mount/cgroup manipulation
								"SYS_PTRACE", // Prevent process tracing outside sandbox
								"MKNOD",      // Prevent device node creation
							},
							Add: []corev1.Capability{
								"SETUID",           // Required for sudo
								"SETGID",           // Required for sudo
								"CHOWN",            // Required for package installation (chown files)
								"DAC_OVERRIDE",     // Required for writing to system dirs (apt/pip)
								"FOWNER",           // Required for package management
								"NET_BIND_SERVICE", // Allow binding to ports < 1024
							},
						},
					},
					Resources: k.buildWorkerResourceRequirements(resOpts),
					VolumeMounts: []corev1.VolumeMount{
						{Name: "workspace", MountPath: "/workspace"},
					},
					ReadinessProbe: &corev1.Probe{
						ProbeHandler: corev1.ProbeHandler{
							HTTPGet: &corev1.HTTPGetAction{
								Path: "/health",
								Port: intstr.FromInt(9090),
							},
						},
						InitialDelaySeconds: 5,
						PeriodSeconds:       10,
						TimeoutSeconds:      5,
						FailureThreshold:    6,
					},
					LivenessProbe: &corev1.Probe{
						ProbeHandler: corev1.ProbeHandler{
							HTTPGet: &corev1.HTTPGetAction{
								Path: "/health",
								Port: intstr.FromInt(9090),
							},
						},
						InitialDelaySeconds: 30,
						PeriodSeconds:       30,
						TimeoutSeconds:      10,
						FailureThreshold:    5, // 30s * 5 = 150s before kill (LLM calls can be slow)
					},
				},
				// Main: runtime (user terminal + web server)
				{
					Name:            "runtime",
					Image:           k.config.DefaultImage,
					ImagePullPolicy: corev1.PullIfNotPresent,
					Command:         []string{"sleep", "infinity"},
					Env:             envVars,
					SecurityContext: &corev1.SecurityContext{
						AllowPrivilegeEscalation: boolPtr(true),
						Capabilities: &corev1.Capabilities{
							Drop: []corev1.Capability{
								"NET_RAW",
								"SYS_ADMIN",
								"SYS_PTRACE",
								"MKNOD",
							},
							Add: []corev1.Capability{
								"SETUID",
								"SETGID",
								"CHOWN",
								"DAC_OVERRIDE",
								"FOWNER",
								"NET_BIND_SERVICE",
							},
						},
					},
					Resources: k.buildRuntimeResourceRequirements(),
					VolumeMounts: []corev1.VolumeMount{
						{Name: "workspace", MountPath: "/workspace"},
					},
				},
			},
			Volumes: []corev1.Volume{
				{
					Name: "workspace",
					VolumeSource: corev1.VolumeSource{
						EmptyDir: &corev1.EmptyDirVolumeSource{
							SizeLimit: resourcePtr(resource.MustParse(k.storageLimit(resOpts))),
						},
					},
				},
			},
		},
	}

	// Only set RuntimeClass if configured (e.g., "kata" for production)
	if k.runtimeClass != "" {
		pod.Spec.RuntimeClassName = &k.runtimeClass
	}

	_, err := k.clientset.CoreV1().Pods(k.namespace).Create(ctx, pod, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("failed to create sandbox pod: %w", err)
	}

	return nil
}

// GetPodIP returns the IP address of a sandbox pod.
// This is used by the Backend to communicate with the agent-worker sidecar.
func (k *K8sClient) GetPodIP(ctx context.Context, sandboxID string) (string, error) {
	pod, err := k.clientset.CoreV1().Pods(k.namespace).Get(ctx, k.podName(sandboxID), metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to get pod: %w", err)
	}
	if pod.Status.PodIP == "" {
		return "", fmt.Errorf("pod %s has no IP assigned yet", k.podName(sandboxID))
	}
	return pod.Status.PodIP, nil
}

// GetPodStatus returns the status of a sandbox pod
func (k *K8sClient) GetPodStatus(ctx context.Context, sandboxID string) (string, error) {
	pod, err := k.clientset.CoreV1().Pods(k.namespace).Get(ctx, k.podName(sandboxID), metav1.GetOptions{})
	if err != nil {
		if errors.IsNotFound(err) {
			return "not_found", nil
		}
		return "", err
	}

	switch pod.Status.Phase {
	case corev1.PodPending:
		return "creating", nil
	case corev1.PodRunning:
		return "running", nil
	case corev1.PodSucceeded:
		return "completed", nil
	case corev1.PodFailed:
		return "failed", nil
	default:
		return string(pod.Status.Phase), nil
	}
}

// WaitForPodReady waits until the pod is ready
func (k *K8sClient) WaitForPodReady(ctx context.Context, sandboxID string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	watcher, err := k.clientset.CoreV1().Pods(k.namespace).Watch(ctx, metav1.ListOptions{
		FieldSelector: fmt.Sprintf("metadata.name=%s", k.podName(sandboxID)),
	})
	if err != nil {
		return fmt.Errorf("failed to watch pod: %w", err)
	}
	defer watcher.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for pod to be ready")
		case event := <-watcher.ResultChan():
			if event.Type == watch.Error {
				return fmt.Errorf("watch error")
			}
			pod, ok := event.Object.(*corev1.Pod)
			if !ok {
				continue
			}
			if pod.Status.Phase == corev1.PodRunning {
				// Check if container is ready
				for _, cond := range pod.Status.Conditions {
					if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
						return nil
					}
				}
			}
			if pod.Status.Phase == corev1.PodFailed {
				return fmt.Errorf("pod failed to start")
			}
		}
	}
}

// ExecInPod executes a command in the sandbox pod using remotecommand (SPDY)
func (k *K8sClient) ExecInPod(ctx context.Context, sandboxID string, command []string) (string, error) {
	podName := k.podName(sandboxID)

	req := k.clientset.CoreV1().RESTClient().
		Post().
		Resource("pods").
		Name(podName).
		Namespace(k.namespace).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: "runtime", // target the runtime container (user-facing)
			Command:   command,
			Stdin:     false,
			Stdout:    true,
			Stderr:    true,
			TTY:       false,
		}, scheme.ParameterCodec)

	exec, err := remotecommand.NewSPDYExecutor(k.restConfig, "POST", req.URL())
	if err != nil {
		return "", fmt.Errorf("failed to create executor: %w", err)
	}

	var stdout, stderr bytes.Buffer
	err = exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdout: &stdout,
		Stderr: &stderr,
	})

	output := stdout.String()
	if stderr.Len() > 0 {
		output += "\n" + stderr.String()
	}

	if err != nil {
		return output, fmt.Errorf("exec failed: %w (output: %s)", err, output)
	}

	return output, nil
}

// ExecInteractive creates an interactive exec session to the pod.
// The caller provides io.Reader/Writer for stdin/stdout/stderr and a TerminalSizeQueue for resize events.
// This blocks until the session ends.
func (k *K8sClient) ExecInteractive(ctx context.Context, sandboxID string, stdin io.Reader, stdout, stderr io.Writer, tszQueue remotecommand.TerminalSizeQueue) error {
	podName := k.podName(sandboxID)

	req := k.clientset.CoreV1().RESTClient().
		Post().
		Resource("pods").
		Name(podName).
		Namespace(k.namespace).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: "runtime", // terminal access goes to the runtime container
			Command:   []string{"/bin/sh"},
			Stdin:     true,
			Stdout:    true,
			Stderr:    true,
			TTY:       true,
		}, scheme.ParameterCodec)

	exec, err := remotecommand.NewSPDYExecutor(k.restConfig, "POST", req.URL())
	if err != nil {
		return fmt.Errorf("failed to create interactive executor: %w", err)
	}

	return exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:             stdin,
		Stdout:            stdout,
		Stderr:            stderr,
		Tty:               true,
		TerminalSizeQueue: tszQueue,
	})
}

// GetPodLogs retrieves logs from the sandbox pod's runtime container
func (k *K8sClient) GetPodLogs(ctx context.Context, sandboxID string, tailLines int64) (string, error) {
	opts := &corev1.PodLogOptions{
		Container: "runtime",
	}
	if tailLines > 0 {
		opts.TailLines = &tailLines
	}

	req := k.clientset.CoreV1().Pods(k.namespace).GetLogs(k.podName(sandboxID), opts)
	stream, err := req.Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to get pod logs: %w", err)
	}
	defer stream.Close()

	logs, err := io.ReadAll(stream)
	if err != nil {
		return "", fmt.Errorf("failed to read logs: %w", err)
	}

	return string(logs), nil
}

// DeleteSandboxPod deletes the sandbox pod and all associated NodePort services.
func (k *K8sClient) DeleteSandboxPod(ctx context.Context, sandboxID string) error {
	// 1. Delete all NodePort services associated with this sandbox
	if err := k.cleanupNodePortServices(ctx, sandboxID); err != nil {
		log.Printf("Warning: failed to cleanup NodePort services for sandbox %s: %v", sandboxID, err)
	}

	// 2. Delete the pod
	err := k.clientset.CoreV1().Pods(k.namespace).Delete(ctx, k.podName(sandboxID), metav1.DeleteOptions{})
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete sandbox pod: %w", err)
	}
	return nil
}

// cleanupNodePortServices deletes all NodePort services that belong to a sandbox.
func (k *K8sClient) cleanupNodePortServices(ctx context.Context, sandboxID string) error {
	// Services are named: sandbox-{sandboxID}-port-{port}
	svcPrefix := fmt.Sprintf("sandbox-%s-port-", sandboxID)

	svcs, err := k.clientset.CoreV1().Services(k.namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list services: %w", err)
	}

	var lastErr error
	for _, svc := range svcs.Items {
		if strings.HasPrefix(svc.Name, svcPrefix) {
			log.Printf("Cleaning up NodePort service: %s", svc.Name)
			if delErr := k.clientset.CoreV1().Services(k.namespace).Delete(ctx, svc.Name, metav1.DeleteOptions{}); delErr != nil {
				if !errors.IsNotFound(delErr) {
					log.Printf("Warning: failed to delete service %s: %v", svc.Name, delErr)
					lastErr = delErr
				}
			}
		}
	}
	return lastErr
}

// ListSandboxPods lists all sandbox pods
func (k *K8sClient) ListSandboxPods(ctx context.Context) ([]string, error) {
	labelSelector := fmt.Sprintf("app.kubernetes.io/managed-by=%s", "agent-sandbox-platform")
	pods, err := k.clientset.CoreV1().Pods(k.namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
	if err != nil {
		return nil, err
	}

	var sandboxIDs []string
	for _, pod := range pods.Items {
		if id, ok := pod.Labels["sandbox-id"]; ok {
			sandboxIDs = append(sandboxIDs, id)
		}
	}

	return sandboxIDs, nil
}

// EnsureNamespace creates the namespace if it doesn't exist
func (k *K8sClient) EnsureNamespace(ctx context.Context) error {
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: k.namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "agent-sandbox-platform",
			},
		},
	}

	_, err := k.clientset.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{})
	if err != nil && !errors.IsAlreadyExists(err) {
		return err
	}

	return nil
}

// podName generates a pod name from sandbox ID
func (k *K8sClient) podName(sandboxID string) string {
	return fmt.Sprintf("sandbox-%s", sandboxID)
}

// buildWorkerResourceRequirements creates K8s resource requirements for the agent-worker container.
// agent-worker는 LLM API 호출 + 모든 도구(shell, pip, npm 등)를 직접 실행합니다.
// 따라서 사용자가 선택한 sandbox 사양의 100%를 agent-worker에 할당합니다.
func (k *K8sClient) buildWorkerResourceRequirements(opts *PodResourceOpts) corev1.ResourceRequirements {
	cpuLimit := k.config.CPULimit
	memLimit := k.config.MemoryLimit
	if opts != nil {
		if opts.CPULimit != "" {
			cpuLimit = opts.CPULimit
		}
		if opts.MemoryLimit != "" {
			memLimit = opts.MemoryLimit
		}
	}
	return corev1.ResourceRequirements{
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse(cpuLimit),
			corev1.ResourceMemory: resource.MustParse(memLimit),
		},
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("500m"),
			corev1.ResourceMemory: resource.MustParse("512Mi"),
		},
	}
}

// buildRuntimeResourceRequirements creates minimal K8s resource requirements for the runtime container.
// runtime 컨테이너는 sleep infinity로 대기하며, 사용자 터미널 접속/웹서버 호스팅 용도입니다.
// 실제 작업은 agent-worker에서 수행하므로 runtime은 최소 리소스만 할당합니다.
func (k *K8sClient) buildRuntimeResourceRequirements() corev1.ResourceRequirements {
	return corev1.ResourceRequirements{
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("500m"),
			corev1.ResourceMemory: resource.MustParse("256Mi"),
		},
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("50m"),
			corev1.ResourceMemory: resource.MustParse("64Mi"),
		},
	}
}

// buildResourceRequirements creates K8s resource requirements from per-sandbox options
func (k *K8sClient) buildResourceRequirements(opts *PodResourceOpts) corev1.ResourceRequirements {
	cpuLimit := k.config.CPULimit
	memLimit := k.config.MemoryLimit
	if opts != nil {
		if opts.CPULimit != "" {
			cpuLimit = opts.CPULimit
		}
		if opts.MemoryLimit != "" {
			memLimit = opts.MemoryLimit
		}
	}
	return corev1.ResourceRequirements{
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse(cpuLimit),
			corev1.ResourceMemory: resource.MustParse(memLimit),
		},
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("100m"),
			corev1.ResourceMemory: resource.MustParse("128Mi"),
		},
	}
}

// storageLimit returns the storage limit from per-sandbox options or global config
func (k *K8sClient) storageLimit(opts *PodResourceOpts) string {
	if opts != nil && opts.StorageLimit != "" {
		return opts.StorageLimit
	}
	return k.config.StorageLimit
}

// resourcePtr returns a pointer to a Quantity
func resourcePtr(q resource.Quantity) *resource.Quantity {
	return &q
}

func int64Ptr(i int64) *int64 {
	return &i
}

func boolPtr(b bool) *bool {
	return &b
}

// PortForwardInfo contains info about an exposed port
type PortForwardInfo struct {
	SandboxID string `json:"sandbox_id"`
	Port      int    `json:"port"`      // container port (e.g. 8000)
	NodePort  int    `json:"node_port"` // externally accessible port (e.g. 31234)
	URL       string `json:"url"`       // e.g. http://localhost:31234
}

// ExposePort creates a NodePort Service to expose a sandbox pod's port externally.
func (k *K8sClient) ExposePort(ctx context.Context, sandboxID string, containerPort int) (*PortForwardInfo, error) {
	svcName := fmt.Sprintf("sandbox-%s-port-%d", sandboxID, containerPort)
	podName := k.podName(sandboxID)

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      svcName,
			Namespace: k.namespace,
			Labels: map[string]string{
				"app":                          "sandbox-port-forward",
				"sandbox-id":                   sandboxID,
				"app.kubernetes.io/managed-by": "agent-sandbox-platform",
			},
		},
		Spec: corev1.ServiceSpec{
			Type: corev1.ServiceTypeNodePort,
			// Select by pod name using the statefulset-style label
			Selector: map[string]string{
				"sandbox-id": sandboxID,
			},
			Ports: []corev1.ServicePort{
				{
					Name:       fmt.Sprintf("port-%d", containerPort),
					Protocol:   corev1.ProtocolTCP,
					Port:       int32(containerPort),
					TargetPort: intstr.FromInt(containerPort),
					// NodePort is auto-assigned by K8s if set to 0
				},
			},
		},
	}

	// Check if the pod has the sandbox-id label (add it if not)
	pod, err := k.clientset.CoreV1().Pods(k.namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("pod not found: %w", err)
	}
	if pod.Labels == nil || pod.Labels["sandbox-id"] != sandboxID {
		if pod.Labels == nil {
			pod.Labels = make(map[string]string)
		}
		pod.Labels["sandbox-id"] = sandboxID
		_, err = k.clientset.CoreV1().Pods(k.namespace).Update(ctx, pod, metav1.UpdateOptions{})
		if err != nil {
			return nil, fmt.Errorf("failed to label pod: %w", err)
		}
	}

	created, err := k.clientset.CoreV1().Services(k.namespace).Create(ctx, svc, metav1.CreateOptions{})
	if err != nil {
		if errors.IsAlreadyExists(err) {
			// Service already exists - get it to return the info
			existing, getErr := k.clientset.CoreV1().Services(k.namespace).Get(ctx, svcName, metav1.GetOptions{})
			if getErr != nil {
				return nil, fmt.Errorf("service exists but failed to get: %w", getErr)
			}
			nodePort := int(existing.Spec.Ports[0].NodePort)
			return &PortForwardInfo{
				SandboxID: sandboxID,
				Port:      containerPort,
				NodePort:  nodePort,
				URL:       fmt.Sprintf("http://localhost:%d", nodePort),
			}, nil
		}
		return nil, fmt.Errorf("failed to create service: %w", err)
	}

	nodePort := int(created.Spec.Ports[0].NodePort)
	return &PortForwardInfo{
		SandboxID: sandboxID,
		Port:      containerPort,
		NodePort:  nodePort,
		URL:       fmt.Sprintf("http://localhost:%d", nodePort),
	}, nil
}

// UnexposePort deletes the NodePort Service for the given port.
func (k *K8sClient) UnexposePort(ctx context.Context, sandboxID string, containerPort int) error {
	svcName := fmt.Sprintf("sandbox-%s-port-%d", sandboxID, containerPort)
	err := k.clientset.CoreV1().Services(k.namespace).Delete(ctx, svcName, metav1.DeleteOptions{})
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete service: %w", err)
	}
	return nil
}

// ListExposedPorts returns all ports currently exposed for a sandbox.
func (k *K8sClient) ListExposedPorts(ctx context.Context, sandboxID string) ([]PortForwardInfo, error) {
	svcList, err := k.clientset.CoreV1().Services(k.namespace).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("sandbox-id=%s,app=sandbox-port-forward", sandboxID),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list services: %w", err)
	}

	var ports []PortForwardInfo
	for _, svc := range svcList.Items {
		for _, p := range svc.Spec.Ports {
			ports = append(ports, PortForwardInfo{
				SandboxID: sandboxID,
				Port:      int(p.Port),
				NodePort:  int(p.NodePort),
				URL:       fmt.Sprintf("http://localhost:%d", p.NodePort),
			})
		}
	}
	return ports, nil
}

// CleanupExposedPorts deletes all port-forward services for a sandbox.
func (k *K8sClient) CleanupExposedPorts(ctx context.Context, sandboxID string) error {
	svcList, err := k.clientset.CoreV1().Services(k.namespace).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("sandbox-id=%s,app=sandbox-port-forward", sandboxID),
	})
	if err != nil {
		return err
	}
	for _, svc := range svcList.Items {
		_ = k.clientset.CoreV1().Services(k.namespace).Delete(ctx, svc.Name, metav1.DeleteOptions{})
	}
	return nil
}

// InstallSkill copies skill files from the host into the sandbox pod's /workspace/.skills/<name>/ directory.
// It uses tar over stdin to transfer the directory contents.
func (k *K8sClient) InstallSkill(ctx context.Context, sandboxID string, skillName string, skillDir string) error {
	// Validate skill name to prevent path traversal
	if !validSkillNameRe.MatchString(skillName) {
		return fmt.Errorf("invalid skill name %q", skillName)
	}

	podName := k.podName(sandboxID)

	// Step 1: Create target directory
	mkdirCmd := []string{"mkdir", "-p", fmt.Sprintf("/workspace/.skills/%s", skillName)}
	if _, err := k.ExecInPod(ctx, sandboxID, mkdirCmd); err != nil {
		return fmt.Errorf("failed to create skill directory: %w", err)
	}

	// Step 2: tar the skill directory on the host and pipe it into the pod
	// We use exec with stdin to stream the tar archive
	tarCmd := []string{"tar", "xf", "-", "-C", fmt.Sprintf("/workspace/.skills/%s", skillName)}

	req := k.clientset.CoreV1().RESTClient().
		Post().
		Resource("pods").
		Name(podName).
		Namespace(k.namespace).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: "runtime",
			Command:   tarCmd,
			Stdin:     true,
			Stdout:    true,
			Stderr:    true,
			TTY:       false,
		}, scheme.ParameterCodec)

	exec, err := remotecommand.NewSPDYExecutor(k.restConfig, "POST", req.URL())
	if err != nil {
		return fmt.Errorf("failed to create executor: %w", err)
	}

	// Create a tar archive of the skill directory
	tarBuf, err := createTarArchive(skillDir)
	if err != nil {
		return fmt.Errorf("failed to create tar archive: %w", err)
	}

	var stdout, stderr bytes.Buffer
	err = exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:  tarBuf,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if err != nil {
		return fmt.Errorf("failed to install skill: %w (stderr: %s)", err, stderr.String())
	}

	log.Printf("[K8s] Installed skill %q in sandbox %s", skillName, sandboxID)
	return nil
}

// validSkillNameRe validates skill names to prevent path traversal.
var validSkillNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// RemoveSkill removes a skill directory from the sandbox pod.
func (k *K8sClient) RemoveSkill(ctx context.Context, sandboxID string, skillName string) error {
	// Validate skill name to prevent path traversal (e.g. "../../etc")
	if !validSkillNameRe.MatchString(skillName) {
		return fmt.Errorf("invalid skill name %q", skillName)
	}

	rmCmd := []string{"rm", "-rf", fmt.Sprintf("/workspace/.skills/%s", skillName)}
	_, err := k.ExecInPod(ctx, sandboxID, rmCmd)
	if err != nil {
		return fmt.Errorf("failed to remove skill: %w", err)
	}
	log.Printf("[K8s] Removed skill %q from sandbox %s", skillName, sandboxID)
	return nil
}

// DownloadFile downloads a file from a sandbox pod by streaming it through tar.
// Returns the raw file contents as a byte buffer.
func (k *K8sClient) DownloadFile(ctx context.Context, sandboxID string, filePath string) ([]byte, string, error) {
	podName := k.podName(sandboxID)

	// Validate path: must be under /workspace and not contain ..
	cleanPath := filepath.Clean(filePath)
	if !strings.HasPrefix(cleanPath, "/workspace/") {
		return nil, "", fmt.Errorf("file path must be under /workspace/")
	}
	if strings.Contains(cleanPath, "..") {
		return nil, "", fmt.Errorf("path traversal not allowed")
	}

	// Use tar to stream the file from the pod
	cmd := []string{"tar", "cf", "-", "-C", filepath.Dir(cleanPath), filepath.Base(cleanPath)}

	req := k.clientset.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(podName).
		Namespace(k.namespace).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: "runtime",
			Command:   cmd,
			Stdin:     false,
			Stdout:    true,
			Stderr:    true,
		}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(k.restConfig, "POST", req.URL())
	if err != nil {
		return nil, "", fmt.Errorf("failed to create executor: %w", err)
	}

	var stdout, stderr bytes.Buffer
	err = executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if err != nil {
		return nil, "", fmt.Errorf("failed to download file: %w (stderr: %s)", err, stderr.String())
	}

	// Extract the single file from the tar archive
	tr := tar.NewReader(&stdout)
	header, err := tr.Next()
	if err != nil {
		return nil, "", fmt.Errorf("failed to read tar: %w", err)
	}

	var content bytes.Buffer
	if _, err := io.Copy(&content, tr); err != nil {
		return nil, "", fmt.Errorf("failed to extract file: %w", err)
	}

	log.Printf("[K8s] Downloaded file %s (%d bytes) from sandbox %s", filePath, content.Len(), sandboxID)
	return content.Bytes(), header.Name, nil
}

// createTarArchive creates a tar archive of a directory into a buffer using Go's archive/tar.
// Security: Uses os.Lstat to avoid following symlinks and validates all paths stay within baseDir.
func createTarArchive(dir string) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	defer tw.Close()

	absBaseDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve base dir: %w", err)
	}

	err = filepath.Walk(absBaseDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip symlinks to prevent including files outside the skill directory
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}

		// Build relative path and verify it stays within base directory
		relPath, err := filepath.Rel(absBaseDir, path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(relPath, "..") {
			return nil // Skip paths that escape the base directory
		}

		// Create tar header
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = relPath

		if err := tw.WriteHeader(header); err != nil {
			return err
		}

		// Write file content (skip directories)
		if info.IsDir() {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		_, err = io.Copy(tw, f)
		return err
	})

	if err != nil {
		return nil, fmt.Errorf("failed to create tar: %w", err)
	}

	return &buf, nil
}

// IsK8sAvailable checks if Kubernetes is available
func IsK8sAvailable() bool {
	// Try in-cluster config first
	_, err := rest.InClusterConfig()
	if err == nil {
		return true
	}

	// Try kubeconfig
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	configOverrides := &clientcmd.ConfigOverrides{}
	kubeConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)
	_, err = kubeConfig.ClientConfig()
	return err == nil
}
