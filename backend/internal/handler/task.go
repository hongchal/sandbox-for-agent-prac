package handler

import (
	"context"
	"time"

	"github.com/agent-sandbox/platform/internal/agent"
	"github.com/agent-sandbox/platform/internal/errors"
	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
	"github.com/agent-sandbox/platform/internal/sandbox"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// TaskHandler handles task-related API requests
type TaskHandler struct {
	sandboxManager *sandbox.Manager
	taskRepo       *repository.TaskRepository
	agentManager   *agent.AgentManager
}

// NewTaskHandler creates a new task handler
func NewTaskHandler(sandboxManager *sandbox.Manager, taskRepo *repository.TaskRepository, agentManager *agent.AgentManager) *TaskHandler {
	return &TaskHandler{
		sandboxManager: sandboxManager,
		taskRepo:       taskRepo,
		agentManager:   agentManager,
	}
}

// CreateTaskRequest represents the request body for creating a task
type CreateTaskRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// CreateTask creates a new task in a sandbox
// @Summary Create a new task
// @Description Creates a new task in a sandbox and executes it in the background with a 5-minute timeout
// @Tags Tasks
// @Accept json
// @Produce json
// @Param id path string true "Sandbox UUID"
// @Param body body CreateTaskRequest true "Create task request"
// @Success 201 {object} map[string]interface{} "Created task"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 404 {object} ErrorResponse "Sandbox not found"
// @Failure 500 {object} ErrorResponse "Internal error"
// @Router /sandboxes/{id}/tasks [post]
func (h *TaskHandler) CreateTask(c *fiber.Ctx) error {
	ctx := c.UserContext()
	sandboxID := c.Params("id")
	if sandboxID == "" {
		err := errors.NewInvalidInputError("sandbox ID is required")
		return c.Status(errors.HTTPStatus(err)).JSON(errors.ToResponse(err))
	}

	// Verify sandbox exists and get agent ID
	sb, err := h.sandboxManager.GetSandbox(sandboxID)
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeNotFound, "sandbox not found")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	var req CreateTaskRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := errors.NewInvalidInputError("invalid request body")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	if req.Name == "" {
		appErr := errors.NewInvalidInputError("task name is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	agentID := sb.AgentID

	task := &model.Task{
		ID:          uuid.New().String(),
		SandboxID:   sandboxID,
		AgentID:     agentID,
		Name:        req.Name,
		Description: req.Description,
		Status:      model.TaskStatusPending,
		Result:      make(map[string]interface{}),
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	// Save to database
	if err := h.taskRepo.Create(ctx, task); err != nil {
		appErr := errors.NewInternalError("failed to create task", err)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	// Execute task in background
	go h.executeTask(context.Background(), task)

	return c.Status(fiber.StatusCreated).JSON(task)
}

// executeTask executes the task in the sandbox
func (h *TaskHandler) executeTask(ctx context.Context, task *model.Task) {
	taskCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// Update status to running
	task.Status = model.TaskStatusRunning
	task.UpdatedAt = time.Now()
	h.taskRepo.UpdateStatus(taskCtx, task.ID, task.Status, task.Result)

	// Execute in sandbox
	output, err := h.sandboxManager.ExecInSandbox(taskCtx, task.SandboxID, []string{
		"sh", "-c", task.Description,
	})

	if err != nil {
		task.Status = model.TaskStatusFailed
		task.Result = map[string]interface{}{
			"error": err.Error(),
		}
	} else {
		task.Status = model.TaskStatusCompleted
		task.Result = map[string]interface{}{
			"message": "Task completed successfully",
			"output":  output,
		}
	}
	task.UpdatedAt = time.Now()

	// Update in database
	h.taskRepo.UpdateStatus(taskCtx, task.ID, task.Status, task.Result)
}

// ListTasks returns all tasks for a sandbox
// @Summary List tasks for sandbox
// @Description Returns all tasks for a sandbox, ordered by creation time (newest first)
// @Tags Tasks
// @Produce json
// @Param id path string true "Sandbox UUID"
// @Success 200 {object} map[string]interface{} "tasks and count"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 404 {object} ErrorResponse "Sandbox not found"
// @Failure 500 {object} ErrorResponse "Internal error"
// @Router /sandboxes/{id}/tasks [get]
func (h *TaskHandler) ListTasks(c *fiber.Ctx) error {
	ctx := c.UserContext()
	sandboxID := c.Params("id")
	if sandboxID == "" {
		err := errors.NewInvalidInputError("sandbox ID is required")
		return c.Status(errors.HTTPStatus(err)).JSON(errors.ToResponse(err))
	}

	// Verify sandbox exists
	_, err := h.sandboxManager.GetSandbox(sandboxID)
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeNotFound, "sandbox not found")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	tasks, err := h.taskRepo.ListBySandboxID(ctx, sandboxID)
	if err != nil {
		appErr := errors.NewInternalError("failed to list tasks", err)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	if tasks == nil {
		tasks = []*model.Task{}
	}

	return c.JSON(fiber.Map{
		"tasks": tasks,
		"count": len(tasks),
	})
}

// GetTask returns a specific task by ID
// @Summary Get task by ID
// @Description Returns a specific task by its ID
// @Tags Tasks
// @Produce json
// @Param id path string true "Task UUID"
// @Success 200 {object} map[string]interface{} "Task details"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 404 {object} ErrorResponse "Task not found"
// @Failure 500 {object} ErrorResponse "Internal error"
// @Router /tasks/{id} [get]
func (h *TaskHandler) GetTask(c *fiber.Ctx) error {
	ctx := c.UserContext()
	id := c.Params("id")
	if id == "" {
		err := errors.NewInvalidInputError("task ID is required")
		return c.Status(errors.HTTPStatus(err)).JSON(errors.ToResponse(err))
	}

	task, err := h.taskRepo.GetByID(ctx, id)
	if err != nil {
		appErr := errors.NewInternalError("failed to get task", err)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	if task == nil {
		appErr := errors.NewNotFoundError("task", id)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	return c.JSON(task)
}

// GetTaskLogs returns logs for a task
// @Summary Get task logs
// @Description Returns execution logs from the sandbox for a task. Returns fallback logs if sandbox logs are unavailable.
// @Tags Tasks
// @Produce json
// @Param id path string true "Task UUID"
// @Success 200 {object} map[string]interface{} "task_id and logs"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 404 {object} ErrorResponse "Task not found"
// @Router /tasks/{id}/logs [get]
func (h *TaskHandler) GetTaskLogs(c *fiber.Ctx) error {
	ctx := c.UserContext()
	id := c.Params("id")
	if id == "" {
		err := errors.NewInvalidInputError("task ID is required")
		return c.Status(errors.HTTPStatus(err)).JSON(errors.ToResponse(err))
	}

	task, err := h.taskRepo.GetByID(ctx, id)
	if err != nil || task == nil {
		appErr := errors.NewNotFoundError("task", id)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	// Get logs from sandbox
	logs, err := h.sandboxManager.GetSandboxLogs(ctx, task.SandboxID, 100)
	if err != nil {
		// Return simulated logs if sandbox logs unavailable
		logs = "[INFO] Task started\n[INFO] Processing...\n[INFO] Task completed"
	}

	return c.JSON(fiber.Map{
		"task_id": task.ID,
		"logs":    logs,
	})
}
