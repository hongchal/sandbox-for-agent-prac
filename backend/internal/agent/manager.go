package agent

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
	"github.com/agent-sandbox/platform/internal/sandbox"
)

// AgentSession wraps a conversation session metadata.
// With the agent-in-sandbox architecture, the ReAct loop runs inside the pod (agent-worker).
// This struct holds session info needed for routing messages to the worker.
type AgentSession struct {
	sessionID     string
	sandboxID     string
	agentID       string
	systemPrompt  string
	toolNames     []string // Tool names configured for this agent
	modelProvider string
	modelName     string
	apiKey        string // BYOK API key (in-memory only, not persisted)
	currentTaskID string // Currently running task ID (empty if idle)
	mu            sync.RWMutex
}

// NOTE: ChatAsync has been removed. The ReAct loop now runs INSIDE the sandbox pod
// via the agent-worker sidecar. Messages are sent to the worker via HTTP.

// CreateSessionRequest contains parameters for creating a new session
type CreateSessionRequest struct {
	OwnerID      string
	SandboxID    string
	AgentID      string
	ModelRequest ModelRequest
}

// AgentManager manages agent session lifecycle and delegates execution to agent-worker sidecars.
type AgentManager struct {
	registry    *Registry
	sandboxMgr  *sandbox.Manager
	agentClient *sandbox.AgentClient // HTTP client for agent-worker sidecars
	auditRepo   *repository.ConversationRepository
	billingRepo *repository.BillingRepository
	stepRepo    *repository.StepRepository
	taskRepo    *repository.TaskRepository
	sessions    map[string]*AgentSession
	mu          sync.RWMutex
	callbackURL string // URL for agent-worker to call back (e.g. "http://backend-svc:8080/internal")
}

// NewAgentManager creates a new agent manager
func NewAgentManager(
	registry *Registry,
	sandboxMgr *sandbox.Manager,
	auditRepo *repository.ConversationRepository,
	billingRepo *repository.BillingRepository,
	stepRepo *repository.StepRepository,
	taskRepo *repository.TaskRepository,
) *AgentManager {
	// Create agent client (may be nil if K8s is unavailable)
	var agentClient *sandbox.AgentClient
	if k8s := sandboxMgr.GetK8sClient(); k8s != nil {
		agentClient = sandbox.NewAgentClient(k8s)
	}

	return &AgentManager{
		registry:    registry,
		sandboxMgr:  sandboxMgr,
		agentClient: agentClient,
		auditRepo:   auditRepo,
		billingRepo: billingRepo,
		stepRepo:    stepRepo,
		taskRepo:    taskRepo,
		sessions:    make(map[string]*AgentSession),
		callbackURL: "http://agent-sandbox-api.agent-sandbox.svc:8080/internal",
	}
}

// CreateSession creates a new agent session.
// With the agent-in-sandbox architecture, we store session metadata here
// and delegate execution to the agent-worker sidecar in the sandbox pod.
func (m *AgentManager) CreateSession(ctx context.Context, req CreateSessionRequest) (*model.ConversationSession, error) {
	sessionID := uuid.New().String()

	// 1. Validate API key (still BYOK)
	if req.ModelRequest.APIKey == "" {
		return nil, fmt.Errorf("API key is required")
	}

	// 2. Load agent definition from registry (tools, prompt, etc.)
	var systemPrompt string
	var toolNames []string
	if agentDef, err := m.registry.GetAgent(req.AgentID); err == nil && agentDef != nil {
		systemPrompt = agentDef.Spec.SystemPrompt // prompt.md에서 로드된 내용
		for _, t := range agentDef.Spec.Tools {
			toolNames = append(toolNames, t.Name)
		}
	}
	if len(toolNames) == 0 {
		toolNames = []string{"shell", "read_file", "write_file", "list_files", "search", "git"}
	}

	// 4. Create DB session record
	session := &model.ConversationSession{
		ID:            sessionID,
		SandboxID:     req.SandboxID,
		AgentID:       req.AgentID,
		Status:        model.SessionStatusActive,
		ModelProvider: req.ModelRequest.Provider,
		ModelName:     req.ModelRequest.ModelName,
		BillingMode:   model.BillingModeBYOK,
	}
	if err := m.auditRepo.CreateSession(ctx, session); err != nil {
		return nil, fmt.Errorf("failed to create session record: %w", err)
	}

	// 5. Create and cache AgentSession (metadata only - no LLM or tools here)
	agentSession := &AgentSession{
		sessionID:     sessionID,
		sandboxID:     req.SandboxID,
		agentID:       req.AgentID,
		systemPrompt:  systemPrompt,
		toolNames:     toolNames,
		modelProvider: req.ModelRequest.Provider,
		modelName:     req.ModelRequest.ModelName,
		apiKey:        req.ModelRequest.APIKey,
	}

	m.mu.Lock()
	m.sessions[sessionID] = agentSession
	m.mu.Unlock()

	log.Printf("Session %s: created for sandbox %s (model: %s/%s, tools: %v)",
		sessionID, req.SandboxID, req.ModelRequest.Provider, req.ModelRequest.ModelName, toolNames)

	return session, nil
}

// SendMessageAsync sends a message to the agent-worker sidecar in the sandbox pod.
// Returns the task ID immediately so the caller can poll for progress.
func (m *AgentManager) SendMessageAsync(ctx context.Context, sessionID, content string) (string, error) {
	m.mu.RLock()
	session, ok := m.sessions[sessionID]
	m.mu.RUnlock()

	if !ok {
		return "", fmt.Errorf("session not found: %s", sessionID)
	}

	// Check if session is already processing
	session.mu.RLock()
	busy := session.currentTaskID != ""
	session.mu.RUnlock()
	if busy {
		return "", fmt.Errorf("session is already processing a message")
	}

	if m.agentClient == nil {
		return "", fmt.Errorf("agent client not available (K8s not connected)")
	}

	// 1. Save user message immediately (visible in chat right away)
	if err := m.auditRepo.SaveMessage(ctx, &model.ConversationMessage{
		SessionID: sessionID, Role: "user", Content: content,
	}); err != nil {
		log.Printf("Warning: failed to save user message: %v", err)
	}

	// 2. Create task record in DB
	taskID := uuid.New().String()
	now := time.Now()

	session.mu.Lock()
	session.currentTaskID = taskID
	session.mu.Unlock()

	if m.taskRepo != nil {
		task := &model.Task{
			ID:          taskID,
			SandboxID:   session.sandboxID,
			AgentID:     session.agentID,
			Name:        fmt.Sprintf("chat-%s", taskID[:8]),
			Description: content,
			Status:      model.TaskStatusRunning,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := m.taskRepo.Create(ctx, task); err != nil {
			log.Printf("Warning: failed to create task record: %v", err)
		}
	}

	// 3. Build conversation history for context
	var history []sandbox.HistoryMsg
	messages, err := m.auditRepo.GetMessages(ctx, sessionID)
	if err == nil {
		for _, msg := range messages {
			// Skip the current user message (already included in chat request)
			if msg.Content == content && msg.Role == "user" {
				continue
			}
			history = append(history, sandbox.HistoryMsg{
				Role:    msg.Role,
				Content: msg.Content,
			})
		}
	}

	// 4. Send to agent-worker via HTTP
	chatReq := sandbox.AgentChatRequest{
		TaskID:    taskID,
		SessionID: sessionID,
		Message:   content,
		History:   history,
		Config: sandbox.AgentChatConfig{
			Provider:     session.modelProvider,
			Model:        session.modelName,
			APIKey:       session.apiKey,
			SystemPrompt: session.systemPrompt,
			MaxSteps:     30,
			MaxTokens:    8192,
			ToolNames:    session.toolNames,
		},
		CallbackURL: m.callbackURL,
	}

	if err := m.agentClient.SendChat(ctx, session.sandboxID, chatReq); err != nil {
		// Reset task state on failure
		session.mu.Lock()
		session.currentTaskID = ""
		session.mu.Unlock()

		if m.taskRepo != nil {
			_ = m.taskRepo.UpdateStatus(ctx, taskID, model.TaskStatusFailed, map[string]interface{}{
				"error": err.Error(),
			})
		}
		return "", fmt.Errorf("failed to send message to agent-worker: %w", err)
	}

	log.Printf("[SendMessageAsync] sent to agent-worker: sessionID=%s sandboxID=%s taskID=%s",
		sessionID, session.sandboxID, taskID)

	return taskID, nil
}

// GetSession retrieves a session by ID
func (m *AgentManager) GetSession(sessionID string) (*AgentSession, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[sessionID]
	return s, ok
}

// GetSessionStatus returns the current processing status of a session.
// It checks local state first, then optionally queries the agent-worker.
func (m *AgentManager) GetSessionStatus(sessionID string) (processing bool, taskID string) {
	m.mu.RLock()
	session, ok := m.sessions[sessionID]
	m.mu.RUnlock()

	if !ok {
		return false, ""
	}

	session.mu.RLock()
	localTaskID := session.currentTaskID
	sandboxID := session.sandboxID
	session.mu.RUnlock()

	if localTaskID != "" {
		// Verify with agent-worker if possible
		if m.agentClient != nil {
			status, err := m.agentClient.GetStatus(context.Background(), sandboxID)
			if err == nil && status.Status == "idle" {
				// Agent-worker is done but we haven't received the callback yet
				// Keep reporting as processing - callback will clean up
				return true, localTaskID
			}
		}
		return true, localTaskID
	}
	return false, ""
}

// ClearTaskID clears the current task ID for a session (called when completion callback arrives)
func (m *AgentManager) ClearTaskID(sessionID string) {
	m.mu.RLock()
	session, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if ok {
		session.mu.Lock()
		session.currentTaskID = ""
		session.mu.Unlock()
	}
}

// GetSessionTools returns the list of tool names for a session
func (m *AgentManager) GetSessionTools(sessionID string) ([]map[string]string, bool) {
	m.mu.RLock()
	session, ok := m.sessions[sessionID]
	m.mu.RUnlock()

	if !ok {
		return nil, false
	}

	// Tool descriptions for display purposes
	toolDescs := map[string]string{
		"shell":       "Execute shell commands",
		"read_file":   "Read file contents",
		"write_file":  "Write content to a file",
		"list_files":  "List files in a directory",
		"search":      "Search for text patterns in files",
		"git":         "Execute git commands",
		"web_browse":  "Fetch content from a URL",
		"python_exec": "Execute Python code",
	}

	tools := make([]map[string]string, 0, len(session.toolNames))
	for _, name := range session.toolNames {
		desc := toolDescs[name]
		if desc == "" {
			desc = name
		}
		tools = append(tools, map[string]string{
			"name":        name,
			"description": desc,
		})
	}
	return tools, true
}

// CloseSession closes a session and removes it from cache
func (m *AgentManager) CloseSession(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	delete(m.sessions, sessionID)
	m.mu.Unlock()
	return m.auditRepo.UpdateSessionStatus(ctx, sessionID, model.SessionStatusClosed)
}

// ExecuteTask starts autonomous execution by sending the task to the agent-worker sidecar.
func (m *AgentManager) ExecuteTask(ctx context.Context, sessionID, sandboxID, agentID, taskID, taskDescription string) error {
	if m.agentClient == nil {
		return fmt.Errorf("agent client not available")
	}

	// Get session for config
	m.mu.RLock()
	session, ok := m.sessions[sessionID]
	m.mu.RUnlock()

	var apiKey, systemPrompt, provider, modelName string
	var toolNames []string

	if ok {
		apiKey = session.apiKey
		systemPrompt = session.systemPrompt
		provider = session.modelProvider
		modelName = session.modelName
		toolNames = session.toolNames
	} else {
		// Fallback
		systemPrompt = "You are a helpful AI agent."
		if agentDef, err := m.registry.GetAgent(agentID); err == nil && agentDef != nil {
			systemPrompt = agentDef.Spec.SystemPrompt
			for _, t := range agentDef.Spec.Tools {
				toolNames = append(toolNames, t.Name)
			}
		}
	}

	chatReq := sandbox.AgentChatRequest{
		TaskID:    taskID,
		SessionID: sessionID,
		Message:   taskDescription,
		Config: sandbox.AgentChatConfig{
			Provider:     provider,
			Model:        modelName,
			APIKey:       apiKey,
			SystemPrompt: systemPrompt,
			MaxSteps:     50,
			MaxTokens:    8192,
			ToolNames:    toolNames,
		},
		CallbackURL: m.callbackURL,
	}

	return m.agentClient.SendChat(ctx, sandboxID, chatReq)
}

// StopExecution stops a running task by sending stop to the agent-worker sidecar.
func (m *AgentManager) StopExecution(taskID string) error {
	// Find the session that owns this task
	m.mu.RLock()
	var sandboxID string
	for _, session := range m.sessions {
		session.mu.RLock()
		if session.currentTaskID == taskID {
			sandboxID = session.sandboxID
		}
		session.mu.RUnlock()
		if sandboxID != "" {
			break
		}
	}
	m.mu.RUnlock()

	if sandboxID == "" {
		return fmt.Errorf("no running execution for task: %s", taskID)
	}

	if m.agentClient == nil {
		return fmt.Errorf("agent client not available")
	}

	return m.agentClient.Stop(context.Background(), sandboxID)
}

// GetStepRepo returns the step repository for direct access
func (m *AgentManager) GetStepRepo() *repository.StepRepository {
	return m.stepRepo
}
