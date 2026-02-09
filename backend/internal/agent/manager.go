package agent

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/google/uuid"
	"github.com/tmc/langchaingo/tools"

	"github.com/agent-sandbox/platform/internal/billing"
	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
	"github.com/agent-sandbox/platform/internal/sandbox"
)

// AgentSession wraps a conversation session with LLM and audit logging
type AgentSession struct {
	trackedModel *billing.TrackedModel
	sessionID    string
	sandboxID    string
	auditRepo    *repository.ConversationRepository
	agentTools   []tools.Tool
	systemPrompt string
}

// Chat sends a message, saves audit logs, and returns the agent response
func (s *AgentSession) Chat(ctx context.Context, message string) (string, error) {
	// 1. Save user message to audit log
	if err := s.auditRepo.SaveMessage(ctx, &model.ConversationMessage{
		SessionID: s.sessionID, Role: "user", Content: message,
	}); err != nil {
		log.Printf("Warning: failed to save user message: %v", err)
	}

	// 2. Call LLM via TrackedModel (usage tracking happens inside)
	response, err := s.trackedModel.Call(ctx, message)
	if err != nil {
		return "", err
	}

	// 3. Save assistant response to audit log
	if err := s.auditRepo.SaveMessage(ctx, &model.ConversationMessage{
		SessionID: s.sessionID, Role: "assistant", Content: response,
	}); err != nil {
		log.Printf("Warning: failed to save assistant message: %v", err)
	}

	return response, nil
}

// CreateSessionRequest contains parameters for creating a new session
type CreateSessionRequest struct {
	OwnerID      string
	SandboxID    string
	AgentID      string
	SystemPrompt string
	ModelRequest ModelRequest
}

// AgentManager manages agent session lifecycle and autonomous execution
type AgentManager struct {
	registry     *Registry
	sandboxMgr   *sandbox.Manager
	toolsMap     map[string][]tools.Tool
	auditRepo    *repository.ConversationRepository
	billingRepo  *repository.BillingRepository
	stepRepo     *repository.StepRepository
	pricingCache *billing.PricingCache
	sessions     map[string]*AgentSession
	mu           sync.RWMutex
	// Execute mode tracking
	cancelFuncs map[string]context.CancelFunc // taskID → cancel
	execMu      sync.Mutex
}

// NewAgentManager creates a new agent manager
func NewAgentManager(
	registry *Registry,
	sandboxMgr *sandbox.Manager,
	auditRepo *repository.ConversationRepository,
	billingRepo *repository.BillingRepository,
	stepRepo *repository.StepRepository,
	pricingCache *billing.PricingCache,
) *AgentManager {
	mgr := &AgentManager{
		registry:     registry,
		sandboxMgr:   sandboxMgr,
		toolsMap:     make(map[string][]tools.Tool),
		auditRepo:    auditRepo,
		billingRepo:  billingRepo,
		stepRepo:     stepRepo,
		pricingCache: pricingCache,
		sessions:     make(map[string]*AgentSession),
		cancelFuncs:  make(map[string]context.CancelFunc),
	}

	// Build tool map from registered agents
	for _, agentModel := range registry.ListAgents() {
		innerTools := CreateToolsFromSpec(agentModel.Spec.Tools)
		mgr.toolsMap[agentModel.ID] = AdaptTools(innerTools)
	}

	return mgr
}

// CreateToolsFromSpec creates tool instances from agent spec tool definitions
func CreateToolsFromSpec(toolSpecs []model.Tool) []Tool {
	var result []Tool
	workDir := "/workspace"

	for _, spec := range toolSpecs {
		switch spec.Name {
		case "read_file":
			result = append(result, NewFileReadTool(workDir))
		case "write_file":
			result = append(result, NewFileWriteTool(workDir))
		case "shell":
			result = append(result, NewShellTool(workDir, nil))
		case "list_files":
			result = append(result, NewListFilesTool(workDir))
		case "search":
			result = append(result, NewSearchTool(workDir))
		case "git":
			result = append(result, NewGitTool(workDir))
		case "web_browse":
			result = append(result, NewWebBrowseTool())
		case "python_exec":
			result = append(result, NewPythonExecTool(workDir))
		default:
			log.Printf("unknown tool: %s, skipping", spec.Name)
		}
	}
	return result
}

// CreateSession creates a new agent session with the user's own API key (BYOK)
func (m *AgentManager) CreateSession(ctx context.Context, req CreateSessionRequest) (*model.ConversationSession, error) {
	sessionID := uuid.New().String()

	// 1. Create LLM model (BYOK - user must have registered a key)
	llmModel, err := CreateModel(req.ModelRequest)
	if err != nil {
		return nil, fmt.Errorf("failed to create LLM model: %w", err)
	}

	// 2. Get pricing info for usage tracking (from cache)
	pricing, err := m.pricingCache.GetPricing(req.ModelRequest.Provider, req.ModelRequest.ModelName)
	if err != nil {
		log.Printf("Warning: pricing not found for %s/%s: %v", req.ModelRequest.Provider, req.ModelRequest.ModelName, err)
		pricing = &model.ModelPricing{
			Provider:  req.ModelRequest.Provider,
			ModelName: req.ModelRequest.ModelName,
		}
	}

	// 3. Wrap with TrackedModel (audit tracking only)
	tracked := billing.NewTrackedModel(llmModel, billing.TrackedModelOpts{
		OwnerID:     req.OwnerID,
		SandboxID:   req.SandboxID,
		SessionID:   sessionID,
		BillingRepo: m.billingRepo,
		Pricing:     pricing,
	})

	// 4. Determine system prompt
	systemPrompt := req.SystemPrompt
	if systemPrompt == "" {
		agentDef, err := m.registry.GetAgent(req.AgentID)
		if err == nil && agentDef != nil {
			systemPrompt = agentDef.Spec.SystemPrompt
		}
	}

	// 5. Create DB session record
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

	// 6. Create and cache AgentSession
	agentTools := m.toolsMap[req.AgentID]
	agentSession := &AgentSession{
		trackedModel: tracked,
		sessionID:    sessionID,
		sandboxID:    req.SandboxID,
		auditRepo:    m.auditRepo,
		agentTools:   agentTools,
		systemPrompt: systemPrompt,
	}

	m.mu.Lock()
	m.sessions[sessionID] = agentSession
	m.mu.Unlock()

	return session, nil
}

// SendMessage sends a message to a session and returns the agent response
func (m *AgentManager) SendMessage(ctx context.Context, sessionID, content string) (*model.ConversationMessage, error) {
	m.mu.RLock()
	session, ok := m.sessions[sessionID]
	m.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}

	response, err := session.Chat(ctx, content)
	if err != nil {
		return nil, err
	}

	// Fetch the most recent assistant message from DB (includes token/cost info)
	messages, err := m.auditRepo.GetRecentMessages(ctx, sessionID, 1)
	if err != nil || len(messages) == 0 {
		return &model.ConversationMessage{
			SessionID: sessionID, Role: "assistant", Content: response,
		}, nil
	}
	return messages[0], nil
}

// GetSession retrieves a session by ID
func (m *AgentManager) GetSession(sessionID string) (*AgentSession, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[sessionID]
	return s, ok
}

// CloseSession closes a session and removes it from cache
func (m *AgentManager) CloseSession(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	delete(m.sessions, sessionID)
	m.mu.Unlock()
	return m.auditRepo.UpdateSessionStatus(ctx, sessionID, model.SessionStatusClosed)
}

// ExecuteTask starts autonomous execution of a task in the background
func (m *AgentManager) ExecuteTask(ctx context.Context, sessionID, sandboxID, agentID, taskID, taskDescription string, trackedModel billing.TrackedModel) error {
	m.execMu.Lock()
	// Check if session already has a running execution
	if _, exists := m.cancelFuncs[taskID]; exists {
		m.execMu.Unlock()
		return fmt.Errorf("task already running: %s", taskID)
	}

	execCtx, cancel := context.WithCancel(context.Background())
	m.cancelFuncs[taskID] = cancel
	m.execMu.Unlock()

	// Get agent system prompt
	systemPrompt := "You are a helpful AI agent. Use the available tools to complete the user's task."
	if agentDef, err := m.registry.GetAgent(agentID); err == nil && agentDef != nil {
		systemPrompt = agentDef.Spec.SystemPrompt
	}

	// Create sandbox-bound tools
	var toolNames []string
	if agentDef, err := m.registry.GetAgent(agentID); err == nil && agentDef != nil {
		for _, t := range agentDef.Spec.Tools {
			toolNames = append(toolNames, t.Name)
		}
	}
	if len(toolNames) == 0 {
		toolNames = []string{"shell", "read_file", "write_file", "list_files", "search", "git"}
	}
	sandboxTools := CreateSandboxToolSet(sandboxID, m.sandboxMgr, toolNames)

	// Create executor
	executor := NewAgentExecutor(AgentExecutorOpts{
		LLM:          &trackedModel,
		Tools:        sandboxTools,
		MaxSteps:     50,
		StepRepo:     m.stepRepo,
		TaskID:       taskID,
		SessionID:    &sessionID,
		SystemPrompt: systemPrompt,
	})

	// Run in background
	go func() {
		defer func() {
			m.execMu.Lock()
			delete(m.cancelFuncs, taskID)
			m.execMu.Unlock()
		}()

		result, err := executor.Run(execCtx, taskDescription)
		if err != nil {
			log.Printf("Task %s execution failed: %v", taskID, err)
		} else {
			log.Printf("Task %s completed: status=%s, steps=%d", taskID, result.Status, result.Steps)
		}
	}()

	return nil
}

// StopExecution stops a running task execution
func (m *AgentManager) StopExecution(taskID string) error {
	m.execMu.Lock()
	cancel, ok := m.cancelFuncs[taskID]
	m.execMu.Unlock()
	if !ok {
		return fmt.Errorf("no running execution for task: %s", taskID)
	}
	cancel()
	return nil
}

// GetStepRepo returns the step repository for direct access
func (m *AgentManager) GetStepRepo() *repository.StepRepository {
	return m.stepRepo
}
