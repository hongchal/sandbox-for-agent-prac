package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
	"github.com/google/uuid"
	"k8s.io/client-go/tools/remotecommand"
)

// Manager manages sandbox instances with K8s and database support
type Manager struct {
	repo           *repository.SandboxRepository
	k8s            *K8sClient
	k8sConfig      *K8sConfig
	useK8s         bool
	cache          map[string]*model.Sandbox // In-memory cache for quick lookups
	callbackTokens map[string]string         // sandboxID -> callback token (for verifying agent-worker callbacks)
	mu             sync.RWMutex
}

// NewManager creates a new sandbox manager
func NewManager() *Manager {
	return &Manager{
		cache:          make(map[string]*model.Sandbox),
		callbackTokens: make(map[string]string),
	}
}

// NewManagerWithK8s creates a manager with K8s support
func NewManagerWithK8s(config *K8sConfig) (*Manager, error) {
	m := NewManager()

	if IsK8sAvailable() {
		k8sClient, err := NewK8sClient(config)
		if err != nil {
			log.Printf("Warning: Failed to initialize K8s client: %v", err)
			log.Println("Using simulated sandbox mode")
		} else {
			m.k8s = k8sClient
			m.k8sConfig = config
			m.useK8s = true
			log.Println("K8s available - using Kata Containers for sandbox isolation")

			// Ensure namespace exists
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := k8sClient.EnsureNamespace(ctx); err != nil {
				log.Printf("Warning: Failed to ensure namespace: %v", err)
			}
		}
	} else {
		log.Println("K8s not available - using simulated sandbox mode")
	}

	return m, nil
}

// NewManagerWithRepo creates a manager with database repository
func NewManagerWithRepo(repo *repository.SandboxRepository, k8sConfig *K8sConfig) (*Manager, error) {
	m, err := NewManagerWithK8s(k8sConfig)
	if err != nil {
		return nil, err
	}
	m.repo = repo
	return m, nil
}

// ResourceOptions holds optional resource limits for a sandbox
type ResourceOptions struct {
	CPULimit     string // e.g. "1", "2", "0.5"
	MemoryLimit  string // e.g. "512Mi", "1Gi", "2Gi"
	StorageLimit string // e.g. "1Gi", "5Gi", "10Gi"
}

// CreateSandbox creates a new sandbox instance with optional resource limits
func (m *Manager) CreateSandbox(ctx context.Context, agentID string, opts *ResourceOptions) (*model.Sandbox, error) {
	if agentID == "" {
		return nil, fmt.Errorf("agent ID is required")
	}

	// Apply defaults if not specified
	cpuLimit := "1"
	memoryLimit := "512Mi"
	storageLimit := "1Gi"
	if opts != nil {
		if opts.CPULimit != "" {
			cpuLimit = opts.CPULimit
		}
		if opts.MemoryLimit != "" {
			memoryLimit = opts.MemoryLimit
		}
		if opts.StorageLimit != "" {
			storageLimit = opts.StorageLimit
		}
	}

	sandbox := &model.Sandbox{
		ID:           uuid.New().String(),
		AgentID:      agentID,
		OwnerID:      nil,
		Status:       model.SandboxStatusCreating,
		CPULimit:     cpuLimit,
		MemoryLimit:  memoryLimit,
		StorageLimit: storageLimit,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	// Save to database if repository is available
	if m.repo != nil {
		if err := m.repo.Create(ctx, sandbox); err != nil {
			return nil, fmt.Errorf("failed to save sandbox: %w", err)
		}
	}

	// Cache the sandbox
	m.mu.Lock()
	m.cache[sandbox.ID] = sandbox
	m.mu.Unlock()

	// Start sandbox in background
	go m.initializeSandbox(sandbox)

	return sandbox, nil
}

// generateCallbackToken creates a cryptographically secure random token.
func generateCallbackToken() (string, error) {
	b := make([]byte, 32) // 256-bit token
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate callback token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// initializeSandbox initializes the sandbox (K8s Pod or simulated)
func (m *Manager) initializeSandbox(sandbox *model.Sandbox) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	if m.useK8s {
		// Generate callback token for this sandbox
		callbackToken, err := generateCallbackToken()
		if err != nil {
			log.Printf("Failed to generate callback token for sandbox %s: %v", sandbox.ID, err)
			m.updateStatus(ctx, sandbox.ID, model.SandboxStatusStopped)
			return
		}

		// Store token in memory for validation
		m.mu.Lock()
		m.callbackTokens[sandbox.ID] = callbackToken
		m.mu.Unlock()

		// Create Pod with Kata runtime - include callback token as env var
		env := map[string]string{
			"SANDBOX_ID":     sandbox.ID,
			"AGENT_ID":       sandbox.AgentID,
			"CALLBACK_TOKEN": callbackToken,
		}

		err = m.k8s.CreateSandboxPod(ctx, sandbox.ID, sandbox.AgentID, env, &PodResourceOpts{
			CPULimit:     sandbox.CPULimit,
			MemoryLimit:  sandbox.MemoryLimit,
			StorageLimit: sandbox.StorageLimit,
		})
		if err != nil {
			log.Printf("Failed to create K8s pod for sandbox %s: %v", sandbox.ID, err)
			m.updateStatus(ctx, sandbox.ID, model.SandboxStatusStopped)
			return
		}

		// Wait for Pod to be ready
		err = m.k8s.WaitForPodReady(ctx, sandbox.ID, 60*time.Second)
		if err != nil {
			log.Printf("K8s pod not ready for sandbox %s: %v", sandbox.ID, err)
			m.updateStatus(ctx, sandbox.ID, model.SandboxStatusStopped)
			return
		}
	} else {
		// Simulated mode - just wait a bit
		time.Sleep(500 * time.Millisecond)
	}

	// Update status to running
	m.updateStatus(ctx, sandbox.ID, model.SandboxStatusRunning)
}

// updateStatus updates sandbox status in cache and database
func (m *Manager) updateStatus(ctx context.Context, id string, status model.SandboxStatus) {
	m.mu.Lock()
	if s, exists := m.cache[id]; exists {
		s.Status = status
		s.UpdatedAt = time.Now()
	}
	m.mu.Unlock()

	if m.repo != nil {
		if err := m.repo.UpdateStatus(ctx, id, status); err != nil {
			log.Printf("Failed to update sandbox status in database: %v", err)
		}
	}
}

// GetSandbox retrieves a sandbox by ID
func (m *Manager) GetSandbox(id string) (*model.Sandbox, error) {
	// Check cache first
	m.mu.RLock()
	sandbox, exists := m.cache[id]
	m.mu.RUnlock()

	if exists {
		return sandbox, nil
	}

	// Try database
	if m.repo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		sandbox, err := m.repo.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if sandbox != nil {
			m.mu.Lock()
			m.cache[id] = sandbox
			m.mu.Unlock()
			return sandbox, nil
		}
	}

	return nil, fmt.Errorf("sandbox not found: %s", id)
}

// ListSandboxes returns all sandboxes, optionally filtered by owner
func (m *Manager) ListSandboxes(ownerID *string) []*model.Sandbox {
	// Try database first
	if m.repo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		sandboxes, err := m.repo.List(ctx, ownerID)
		if err == nil && len(sandboxes) > 0 {
			return sandboxes
		}
	}

	// Fall back to cache
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*model.Sandbox
	for _, sandbox := range m.cache {
		if ownerID == nil {
			result = append(result, sandbox)
		} else if sandbox.OwnerID != nil && *sandbox.OwnerID == *ownerID {
			result = append(result, sandbox)
		} else if sandbox.OwnerID == nil {
			result = append(result, sandbox)
		}
	}

	return result
}

// ClaimSandbox marks a sandbox as owned by a user
func (m *Manager) ClaimSandbox(ctx context.Context, id string, ownerID string) (*model.Sandbox, error) {
	if ownerID == "" {
		return nil, fmt.Errorf("owner ID is required")
	}

	sandbox, err := m.GetSandbox(id)
	if err != nil {
		return nil, err
	}

	if sandbox.OwnerID != nil {
		return nil, fmt.Errorf("sandbox is already owned by: %s", *sandbox.OwnerID)
	}

	m.mu.Lock()
	sandbox.OwnerID = &ownerID
	sandbox.Status = model.SandboxStatusOwned
	sandbox.UpdatedAt = time.Now()
	m.mu.Unlock()

	// Update database
	if m.repo != nil {
		if err := m.repo.Update(ctx, sandbox); err != nil {
			return nil, fmt.Errorf("failed to update sandbox: %w", err)
		}
	}

	return sandbox, nil
}

// DeleteSandbox removes a sandbox
func (m *Manager) DeleteSandbox(ctx context.Context, id string) error {
	sandbox, err := m.GetSandbox(id)
	if err != nil {
		return err
	}

	// Delete K8s Pod if using K8s
	if m.useK8s {
		if err := m.k8s.DeleteSandboxPod(ctx, sandbox.ID); err != nil {
			log.Printf("Warning: failed to delete K8s pod for sandbox %s: %v", id, err)
		}
	}

	// Remove from cache and token store
	m.mu.Lock()
	delete(m.cache, id)
	delete(m.callbackTokens, id)
	m.mu.Unlock()

	// Remove from database
	if m.repo != nil {
		if err := m.repo.Delete(ctx, id); err != nil {
			return fmt.Errorf("failed to delete sandbox from database: %w", err)
		}
	}

	return nil
}

// ExecInSandbox executes a command in a sandbox
func (m *Manager) ExecInSandbox(ctx context.Context, id string, command []string) (string, error) {
	sandbox, err := m.GetSandbox(id)
	if err != nil {
		return "", err
	}

	if sandbox.Status != model.SandboxStatusRunning && sandbox.Status != model.SandboxStatusOwned {
		return "", fmt.Errorf("sandbox is not running")
	}

	if m.useK8s {
		return m.k8s.ExecInPod(ctx, id, command)
	}

	// Simulated mode - return mock output
	return fmt.Sprintf("Simulated execution of: %v", command), nil
}

// ExecInteractive opens an interactive shell session to the sandbox pod.
func (m *Manager) ExecInteractive(ctx context.Context, id string, stdin io.Reader, stdout, stderr io.Writer, tszQueue remotecommand.TerminalSizeQueue) error {
	sandbox, err := m.GetSandbox(id)
	if err != nil {
		return err
	}
	if sandbox.Status != model.SandboxStatusRunning && sandbox.Status != model.SandboxStatusOwned {
		return fmt.Errorf("sandbox is not running")
	}
	if !m.useK8s {
		return fmt.Errorf("interactive exec not supported in simulated mode")
	}
	return m.k8s.ExecInteractive(ctx, id, stdin, stdout, stderr, tszQueue)
}

// DownloadFile downloads a file from the sandbox pod and returns its contents.
func (m *Manager) DownloadFile(ctx context.Context, id string, filePath string) ([]byte, string, error) {
	sandbox, err := m.GetSandbox(id)
	if err != nil {
		return nil, "", err
	}
	if sandbox.Status != model.SandboxStatusRunning && sandbox.Status != model.SandboxStatusOwned {
		return nil, "", fmt.Errorf("sandbox is not running")
	}
	if !m.useK8s {
		return nil, "", fmt.Errorf("file download not supported in simulated mode")
	}
	return m.k8s.DownloadFile(ctx, id, filePath)
}

// ExposePort exposes a sandbox pod port via NodePort Service.
func (m *Manager) ExposePort(ctx context.Context, id string, port int) (*PortForwardInfo, error) {
	if !m.useK8s {
		return nil, fmt.Errorf("port forwarding not supported in simulated mode")
	}
	return m.k8s.ExposePort(ctx, id, port)
}

// UnexposePort removes a port exposure for a sandbox.
func (m *Manager) UnexposePort(ctx context.Context, id string, port int) error {
	if !m.useK8s {
		return fmt.Errorf("port forwarding not supported in simulated mode")
	}
	return m.k8s.UnexposePort(ctx, id, port)
}

// ListExposedPorts returns all exposed ports for a sandbox.
func (m *Manager) ListExposedPorts(ctx context.Context, id string) ([]PortForwardInfo, error) {
	if !m.useK8s {
		return nil, nil
	}
	return m.k8s.ListExposedPorts(ctx, id)
}

// GetSandboxLogs retrieves logs from a sandbox
func (m *Manager) GetSandboxLogs(ctx context.Context, id string, tail int) (string, error) {
	_, err := m.GetSandbox(id)
	if err != nil {
		return "", err
	}

	if m.useK8s {
		return m.k8s.GetPodLogs(ctx, id, int64(tail))
	}

	// Simulated mode
	return "[INFO] Sandbox started\n[INFO] Agent initialized\n[INFO] Ready for tasks", nil
}

// GetPodStatus returns the K8s pod status for a sandbox
func (m *Manager) GetPodStatus(ctx context.Context, id string) (string, error) {
	if m.useK8s {
		return m.k8s.GetPodStatus(ctx, id)
	}
	return "simulated", nil
}

// ValidateCallbackToken checks if the given token matches the one issued for the sandbox.
func (m *Manager) ValidateCallbackToken(sandboxID, token string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	expected, exists := m.callbackTokens[sandboxID]
	if !exists {
		return false
	}
	return expected == token
}

// GetK8sClient returns the underlying K8s client (may be nil if K8s is not available).
func (m *Manager) GetK8sClient() *K8sClient {
	return m.k8s
}
