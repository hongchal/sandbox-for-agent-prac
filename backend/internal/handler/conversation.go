package handler

import (
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	agentpkg "github.com/agent-sandbox/platform/internal/agent"
	"github.com/agent-sandbox/platform/internal/crypto"
	apperrors "github.com/agent-sandbox/platform/internal/errors"
	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
)

// ConversationHandler handles conversation-related API requests
type ConversationHandler struct {
	agentManager *agentpkg.AgentManager
	convRepo     *repository.ConversationRepository
	billingRepo  *repository.BillingRepository
}

// NewConversationHandler creates a new conversation handler
func NewConversationHandler(
	agentManager *agentpkg.AgentManager,
	convRepo *repository.ConversationRepository,
	billingRepo *repository.BillingRepository,
) *ConversationHandler {
	return &ConversationHandler{
		agentManager: agentManager,
		convRepo:     convRepo,
		billingRepo:  billingRepo,
	}
}

// CreateConversationRequest represents the request body for creating a conversation
type CreateConversationRequest struct {
	ModelProvider string `json:"model_provider"`
	ModelName     string `json:"model_name"`
	AgentID       string `json:"agent_id,omitempty"` // optional, defaults to "code-generator"
}

// CreateConversation creates a new conversation session
// @Summary Create conversation session
// @Description Creates a new conversation session with model selection
// @Tags Conversations
// @Accept json
// @Produce json
// @Param id path string true "Sandbox UUID"
// @Param body body CreateConversationRequest true "Create conversation request"
// @Success 201 {object} map[string]interface{} "Created session"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 402 {object} ErrorResponse "Usage limit exceeded"
// @Failure 500 {object} ErrorResponse "Internal error"
// @Router /sandboxes/{id}/conversations [post]
func (h *ConversationHandler) CreateConversation(c *fiber.Ctx) error {
	// IMPORTANT: strings.Clone copies Fiber's reusable buffer so it won't be overwritten
	sandboxID := strings.Clone(c.Params("id"))
	if sandboxID == "" {
		err := apperrors.NewInvalidInputError("sandbox ID is required")
		return c.Status(apperrors.HTTPStatus(err)).JSON(apperrors.ToResponse(err))
	}

	var req CreateConversationRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := apperrors.NewInvalidInputError("invalid request body")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	if req.ModelProvider == "" || req.ModelName == "" {
		appErr := apperrors.NewInvalidInputError("model_provider and model_name are required")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	// MVP: use "default" as owner ID (no auth yet)
	ownerID := "default"

	// Look up user's registered API key (BYOK required)
	userKey, err := h.billingRepo.GetAPIKey(c.Context(), ownerID, req.ModelProvider)
	if err != nil || userKey == nil {
		return c.Status(401).JSON(ErrorResponse{
			Error: fmt.Sprintf("No API key registered for %s. Register one via POST /api/v1/api-keys", req.ModelProvider),
			Code:  "API_KEY_REQUIRED",
		})
	}

	apiKey := ""
	if crypto.IsInitialized() {
		apiKey, err = crypto.Decrypt(userKey.EncryptedKey)
		if err != nil {
			return c.Status(401).JSON(ErrorResponse{Error: "Failed to decrypt API key", Code: "INVALID_API_KEY"})
		}
	} else {
		return c.Status(500).JSON(ErrorResponse{Error: "Encryption not configured", Code: "INTERNAL_ERROR"})
	}

	agentID := req.AgentID
	if agentID == "" {
		agentID = "code-generator"
	}

	session, err := h.agentManager.CreateSession(c.Context(), agentpkg.CreateSessionRequest{
		OwnerID:   ownerID,
		SandboxID: sandboxID,
		AgentID:   agentID,
		ModelRequest: agentpkg.ModelRequest{
			Provider:  req.ModelProvider,
			ModelName: req.ModelName,
			APIKey:    apiKey,
		},
	})
	if err != nil {
		appErr := apperrors.NewInternalError("failed to create session", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	return c.Status(fiber.StatusCreated).JSON(session)
}

// ListConversations lists all conversation sessions for a sandbox
// @Summary List conversation sessions
// @Description Returns all conversation sessions for a sandbox
// @Tags Conversations
// @Produce json
// @Param id path string true "Sandbox UUID"
// @Success 200 {object} map[string]interface{} "conversations and count"
// @Router /sandboxes/{id}/conversations [get]
func (h *ConversationHandler) ListConversations(c *fiber.Ctx) error {
	sandboxID := strings.Clone(c.Params("id"))
	sessions, err := h.convRepo.ListSessionsBySandbox(c.Context(), sandboxID)
	if err != nil {
		appErr := apperrors.NewInternalError("failed to list sessions", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	if sessions == nil {
		sessions = make([]*model.ConversationSession, 0)
	}
	return c.JSON(fiber.Map{"conversations": sessions, "count": len(sessions)})
}

// SendMessageRequest represents the request body for sending a message
type SendMessageRequest struct {
	Content string `json:"content"`
}

// SendMessage sends a message to a conversation and starts the agent asynchronously
// @Summary Send message
// @Description Sends a user message and starts agent processing in the background.
//
//	Poll /conversations/{id}/status and /tasks/{taskId}/steps for progress.
//
// @Tags Conversations
// @Accept json
// @Produce json
// @Param id path string true "Session UUID"
// @Param body body SendMessageRequest true "Send message request"
// @Success 202 {object} map[string]interface{} "Accepted - processing started"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 409 {object} ErrorResponse "Session busy"
// @Failure 502 {object} ErrorResponse "LLM error"
// @Router /conversations/{id}/messages [post]
func (h *ConversationHandler) SendMessage(c *fiber.Ctx) error {
	sessionID := strings.Clone(c.Params("id"))

	var req SendMessageRequest
	if err := c.BodyParser(&req); err != nil || req.Content == "" {
		appErr := apperrors.NewInvalidInputError("content is required")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	taskID, err := h.agentManager.SendMessageAsync(c.Context(), sessionID, req.Content)
	if err != nil {
		if strings.Contains(err.Error(), "already processing") {
			return c.Status(409).JSON(ErrorResponse{Error: err.Error(), Code: "SESSION_BUSY"})
		}
		return c.Status(502).JSON(ErrorResponse{Error: "agent error: " + err.Error(), Code: "LLM_ERROR"})
	}

	return c.Status(fiber.StatusAccepted).JSON(fiber.Map{
		"status":  "processing",
		"task_id": taskID,
		"message": "메시지를 수신했습니다. 에이전트가 작업을 시작합니다.",
	})
}

// GetMessages returns the message history for a conversation session
// @Summary Get message history
// @Description Returns all messages for a session (permanent audit log)
// @Tags Conversations
// @Produce json
// @Param id path string true "Session UUID"
// @Success 200 {object} map[string]interface{} "messages and count"
// @Router /conversations/{id}/messages [get]
func (h *ConversationHandler) GetMessages(c *fiber.Ctx) error {
	sessionID := strings.Clone(c.Params("id"))
	messages, err := h.convRepo.GetMessages(c.Context(), sessionID)
	if err != nil {
		appErr := apperrors.NewInternalError("failed to get messages", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	if messages == nil {
		messages = make([]*model.ConversationMessage, 0)
	}
	return c.JSON(fiber.Map{"messages": messages, "count": len(messages)})
}

// CloseConversation closes a conversation session
// @Summary Close conversation
// @Description Closes a conversation session
// @Tags Conversations
// @Param id path string true "Session UUID"
// @Success 204 "No Content"
// @Router /conversations/{id} [delete]
func (h *ConversationHandler) CloseConversation(c *fiber.Ctx) error {
	sessionID := strings.Clone(c.Params("id"))
	if err := h.agentManager.CloseSession(c.Context(), sessionID); err != nil {
		appErr := apperrors.NewInternalError("failed to close session", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// GetSessionStatus returns whether the session is currently processing
// @Summary Get session status
// @Description Returns if the agent is currently processing and the active task ID
// @Tags Conversations
// @Produce json
// @Param id path string true "Session UUID"
// @Success 200 {object} map[string]interface{}
// @Router /conversations/{id}/status [get]
func (h *ConversationHandler) GetSessionStatus(c *fiber.Ctx) error {
	sessionID := strings.Clone(c.Params("id"))
	processing, taskID := h.agentManager.GetSessionStatus(sessionID)
	return c.JSON(fiber.Map{
		"processing": processing,
		"task_id":    taskID,
	})
}

// GetTools returns the list of tools available to a conversation session
// @Summary Get session tools
// @Description Returns the tools available in this session's sandbox
// @Tags Conversations
// @Produce json
// @Param id path string true "Session UUID"
// @Success 200 {object} map[string]interface{} "tools list"
// @Failure 404 {object} ErrorResponse "Session not found"
// @Router /conversations/{id}/tools [get]
func (h *ConversationHandler) GetTools(c *fiber.Ctx) error {
	sessionID := strings.Clone(c.Params("id"))
	tools, ok := h.agentManager.GetSessionTools(sessionID)
	if !ok {
		appErr := apperrors.NewNotFoundError("session", sessionID)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	return c.JSON(fiber.Map{"tools": tools, "count": len(tools)})
}

// ExecuteTaskRequest represents the request body for starting autonomous execution
type ExecuteTaskRequest struct {
	Task string `json:"task"`
}

// ExecuteTask starts autonomous execution of a task
// @Summary Start autonomous execution
// @Tags Execution
// @Accept json
// @Produce json
// @Param id path string true "Session UUID"
// @Param body body ExecuteTaskRequest true "Task to execute"
// @Success 201 {object} map[string]interface{} "Task created"
// @Router /sessions/{id}/execute [post]
func (h *ConversationHandler) ExecuteTask(c *fiber.Ctx) error {
	sessionID := strings.Clone(c.Params("id"))

	var req ExecuteTaskRequest
	if err := c.BodyParser(&req); err != nil || req.Task == "" {
		appErr := apperrors.NewInvalidInputError("task is required")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	// Get session info
	session, err := h.convRepo.GetSession(c.Context(), sessionID)
	if err != nil || session == nil {
		appErr := apperrors.NewNotFoundError("session", sessionID)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	// Create unique task ID
	taskID := uuid.New().String()

	// Start execution via agent-worker sidecar
	if err := h.agentManager.ExecuteTask(c.Context(), sessionID, session.SandboxID, session.AgentID, taskID, req.Task); err != nil {
		return c.Status(409).JSON(ErrorResponse{Error: err.Error(), Code: "CONFLICT"})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"task_id": taskID,
		"status":  "running",
		"message": "자율 실행이 시작되었습니다.",
	})
}

// StopExecution stops a running task
// @Summary Stop execution
// @Tags Execution
// @Param id path string true "Task ID"
// @Success 200 {object} map[string]interface{}
// @Router /tasks/{id}/stop [post]
func (h *ConversationHandler) StopExecution(c *fiber.Ctx) error {
	taskID := strings.Clone(c.Params("id"))
	if err := h.agentManager.StopExecution(taskID); err != nil {
		return c.Status(404).JSON(ErrorResponse{Error: err.Error(), Code: "NOT_FOUND"})
	}
	return c.JSON(fiber.Map{"status": "stopped"})
}

// GetExecutionSteps returns execution step logs
// @Summary Get execution steps
// @Tags Execution
// @Produce json
// @Param id path string true "Task ID"
// @Param after query string false "Step ID for incremental polling"
// @Success 200 {object} map[string]interface{}
// @Router /tasks/{id}/steps [get]
func (h *ConversationHandler) GetExecutionSteps(c *fiber.Ctx) error {
	taskID := strings.Clone(c.Params("id"))
	afterID := strings.Clone(c.Query("after"))

	stepRepo := h.agentManager.GetStepRepo()
	if stepRepo == nil {
		return c.JSON(fiber.Map{"steps": []interface{}{}, "count": 0})
	}

	var steps []*model.ExecutionStep
	var err error
	if afterID != "" {
		steps, err = stepRepo.ListAfterID(c.Context(), taskID, afterID)
	} else {
		steps, err = stepRepo.ListByTaskID(c.Context(), taskID)
	}

	if err != nil {
		appErr := apperrors.NewInternalError("failed to get steps", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	if steps == nil {
		steps = make([]*model.ExecutionStep, 0)
	}

	return c.JSON(fiber.Map{"steps": steps, "count": len(steps)})
}
