package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
	Namespace     string
	RuntimeClass  string // "kata" for Kata Containers
	DefaultImage  string
	CPULimit      string
	MemoryLimit   string
	StorageLimit  string
	Labels        map[string]string
}

// DefaultK8sConfig returns default configuration
func DefaultK8sConfig() *K8sConfig {
	return &K8sConfig{
		Namespace:    "agent-sandbox",
		RuntimeClass: "kata", // Kata Containers with Firecracker
		DefaultImage: "ghcr.io/agent-sandbox/agent-runtime:latest",
		CPULimit:     "1",
		MemoryLimit:  "512Mi",
		StorageLimit: "1Gi",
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

// CreateSandboxPod creates a new Pod for a sandbox
func (k *K8sClient) CreateSandboxPod(ctx context.Context, sandboxID string, agentID string, env map[string]string) error {
	// Build environment variables
	envVars := []corev1.EnvVar{
		{Name: "SANDBOX_ID", Value: sandboxID},
		{Name: "AGENT_ID", Value: agentID},
	}
	for key, value := range env {
		envVars = append(envVars, corev1.EnvVar{Name: key, Value: value})
	}

	// Build labels
	labels := map[string]string{
		"sandbox-id": sandboxID,
		"agent-id":   agentID,
	}
	for key, value := range k.config.Labels {
		labels[key] = value
	}

	// Create Pod spec with Kata runtime
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      k.podName(sandboxID),
			Namespace: k.namespace,
			Labels:    labels,
		},
		Spec: corev1.PodSpec{
			RuntimeClassName: &k.runtimeClass, // Use Kata Containers
			RestartPolicy:    corev1.RestartPolicyNever,
			Containers: []corev1.Container{
				{
					Name:  "agent",
					Image: k.config.DefaultImage,
					Env:   envVars,
					Resources: corev1.ResourceRequirements{
						Limits: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse(k.config.CPULimit),
							corev1.ResourceMemory: resource.MustParse(k.config.MemoryLimit),
						},
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("100m"),
							corev1.ResourceMemory: resource.MustParse("128Mi"),
						},
					},
					VolumeMounts: []corev1.VolumeMount{
						{
							Name:      "workspace",
							MountPath: "/workspace",
						},
					},
				},
			},
			Volumes: []corev1.Volume{
				{
					Name: "workspace",
					VolumeSource: corev1.VolumeSource{
						EmptyDir: &corev1.EmptyDirVolumeSource{
							SizeLimit: resourcePtr(resource.MustParse(k.config.StorageLimit)),
						},
					},
				},
			},
		},
	}

	_, err := k.clientset.CoreV1().Pods(k.namespace).Create(ctx, pod, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("failed to create sandbox pod: %w", err)
	}

	return nil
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
			Container: "agent",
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

// GetPodLogs retrieves logs from the sandbox pod
func (k *K8sClient) GetPodLogs(ctx context.Context, sandboxID string, tailLines int64) (string, error) {
	opts := &corev1.PodLogOptions{
		Container: "agent",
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

// DeleteSandboxPod deletes the sandbox pod
func (k *K8sClient) DeleteSandboxPod(ctx context.Context, sandboxID string) error {
	err := k.clientset.CoreV1().Pods(k.namespace).Delete(ctx, k.podName(sandboxID), metav1.DeleteOptions{})
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete sandbox pod: %w", err)
	}
	return nil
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

// resourcePtr returns a pointer to a Quantity
func resourcePtr(q resource.Quantity) *resource.Quantity {
	return &q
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
