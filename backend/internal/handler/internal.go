package handler

import (
	"strings"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
	"github.com/gofiber/fiber/v2"
)

// CallbackTokenValidator can validate a callback token for a given sandbox.
type CallbackTokenValidator interface {
	ValidateCallbackToken(sandboxID, token string) bool
}

// AgentManagerInterface defines the methods that InternalHandler needs from AgentManager.
// This avoids a circular import between handler and agent packages.
type AgentManagerInterface interface {
	ClearTaskID(sessionID string)
}

// InternalHandler handles callbacks from agent-worker sidecars running inside sandbox pods.
// These endpoints are NOT exposed to the frontend - they are called by agent-worker only.
type InternalHandler struct {
	stepRepo     *repository.StepRepository
	taskRepo     *repository.TaskRepository
	convRepo     *repository.ConversationRepository
	agentManager AgentManagerInterface
}

// NewInternalHandler creates a new internal handler.
func NewInternalHandler(stepRepo *repository.StepRepository, taskRepo *repository.TaskRepository, convRepo *repository.ConversationRepository, agentMgr AgentManagerInterface) *InternalHandler {
	return &InternalHandler{
		stepRepo:     stepRepo,
		taskRepo:     taskRepo,
		convRepo:     convRepo,
		agentManager: agentMgr,
	}
}

// StepCallbackRequest is the JSON payload from agent-worker for reporting a step.
type StepCallbackRequest struct {
	TaskID     string  `json:"task_id"`
	SessionID  string  `json:"session_id"`
	StepNumber int     `json:"step_number"`
	StepType   string  `json:"step_type"` // thought, action, observation, finish, error
	ToolName   *string `json:"tool_name,omitempty"`
	ToolInput  *string `json:"tool_input,omitempty"`
	ToolOutput *string `json:"tool_output,omitempty"`
	Content    *string `json:"content,omitempty"`
	DurationMs *int    `json:"duration_ms,omitempty"`
}

// CompleteCallbackRequest is the JSON payload from agent-worker when the task is done.
type CompleteCallbackRequest struct {
	TaskID     string `json:"task_id"`
	SessionID  string `json:"session_id"`
	Status     string `json:"status"` // completed, failed, max_steps_reached, interrupted
	Response   string `json:"response"`
	TotalSteps int    `json:"total_steps"`
	Error      string `json:"error,omitempty"`
}

// HandleStep saves an execution step reported by the agent-worker.
// POST /internal/steps
func (h *InternalHandler) HandleStep(c *fiber.Ctx) error {
	var req StepCallbackRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request body"})
	}

	if req.TaskID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "task_id is required"})
	}

	sessionID := req.SessionID
	step := &model.ExecutionStep{
		TaskID:     req.TaskID,
		SessionID:  &sessionID,
		StepNumber: req.StepNumber,
		StepType:   req.StepType,
		ToolName:   req.ToolName,
		ToolInput:  req.ToolInput,
		ToolOutput: req.ToolOutput,
		Content:    req.Content,
		DurationMs: req.DurationMs,
	}

	if err := h.stepRepo.Save(c.Context(), step); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to save step: " + err.Error()})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"status": "saved", "step_id": step.ID})
}

// HandleComplete processes a task completion callback from agent-worker.
// POST /internal/complete
func (h *InternalHandler) HandleComplete(c *fiber.Ctx) error {
	var req CompleteCallbackRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request body"})
	}

	if req.TaskID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "task_id is required"})
	}

	// 1. Update task status
	taskStatus := model.TaskStatusCompleted
	switch req.Status {
	case "failed":
		taskStatus = model.TaskStatusFailed
	case "max_steps_reached":
		taskStatus = model.TaskStatusCompleted // treat as completed with note
	case "interrupted":
		taskStatus = model.TaskStatusFailed
	}

	result := map[string]interface{}{
		"output":      req.Response,
		"total_steps": req.TotalSteps,
	}
	if req.Error != "" {
		result["error"] = req.Error
	}

	if err := h.taskRepo.UpdateStatus(c.Context(), req.TaskID, taskStatus, result); err != nil {
		// Log but don't fail - the step data is more important
		c.Context().Logger().Printf("Warning: failed to update task status: %v", err)
	}

	// 2. Save assistant message to conversation
	if req.SessionID != "" && req.Response != "" {
		response := req.Response
		if req.Status != "completed" {
			response = "[" + req.Status + "] " + response
		}
		msg := &model.ConversationMessage{
			SessionID: req.SessionID,
			Role:      "assistant",
			Content:   response,
		}
		if err := h.convRepo.SaveMessage(c.Context(), msg); err != nil {
			c.Context().Logger().Printf("Warning: failed to save assistant message: %v", err)
		}
	}

	// 3. Clear the session's active task ID
	if req.SessionID != "" && h.agentManager != nil {
		h.agentManager.ClearTaskID(req.SessionID)
	}

	// 4. Save an error message if the task failed
	if req.Error != "" && req.SessionID != "" {
		errContent := "실행 중 오류가 발생했습니다: " + req.Error
		// Only save if we didn't already save a response above
		if req.Response == "" {
			msg := &model.ConversationMessage{
				SessionID: req.SessionID,
				Role:      "assistant",
				Content:   errContent,
			}
			_ = h.convRepo.SaveMessage(c.Context(), msg)
		}
	}

	return c.JSON(fiber.Map{"status": "ok"})
}

// ValidateCallbackAuth is a middleware that verifies the agent-worker callback token.
// It checks the Authorization header (Bearer token) against the token issued during sandbox creation.
func ValidateCallbackAuth(validator CallbackTokenValidator) fiber.Handler {
	return func(c *fiber.Ctx) error {
		sandboxID := strings.TrimSpace(c.Get("X-Sandbox-ID"))
		if sandboxID == "" {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "X-Sandbox-ID header is required",
			})
		}

		// Extract Bearer token from Authorization header
		authHeader := strings.TrimSpace(c.Get("Authorization"))
		if authHeader == "" {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Authorization header is required",
			})
		}

		token := strings.TrimPrefix(authHeader, "Bearer ")
		if token == authHeader || token == "" {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "invalid Authorization format, expected: Bearer <token>",
			})
		}

		// Validate token against the one issued for this sandbox
		if !validator.ValidateCallbackToken(sandboxID, token) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "invalid callback token for sandbox: " + sandboxID,
			})
		}

		// Store sandboxID in locals for handlers to use
		c.Locals("sandboxID", sandboxID)
		return c.Next()
	}
}
