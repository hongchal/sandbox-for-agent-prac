package handler

import (
	"context"
	"time"

	"github.com/agent-sandbox/platform/internal/errors"
	"github.com/agent-sandbox/platform/internal/sandbox"
	"github.com/gofiber/fiber/v2"
)

// SandboxHandler handles sandbox-related API requests
type SandboxHandler struct {
	manager *sandbox.Manager
}

// NewSandboxHandler creates a new sandbox handler
func NewSandboxHandler(manager *sandbox.Manager) *SandboxHandler {
	return &SandboxHandler{
		manager: manager,
	}
}

// CreateSandboxRequest represents the request body for creating a sandbox
type CreateSandboxRequest struct {
	AgentID string `json:"agent_id"`
}

// CreateSandbox creates a new sandbox
// @Summary Create a new sandbox
// @Description Creates a new sandbox with the specified agent template
// @Tags Sandboxes
// @Accept json
// @Produce json
// @Param body body CreateSandboxRequest true "Create sandbox request"
// @Success 201 {object} map[string]interface{} "Created sandbox"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 500 {object} ErrorResponse "Internal error"
// @Router /sandboxes [post]
func (h *SandboxHandler) CreateSandbox(c *fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.UserContext(), 30*time.Second)
	defer cancel()
	var req CreateSandboxRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := errors.NewInvalidInputError("invalid request body")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	if req.AgentID == "" {
		appErr := errors.NewInvalidInputError("agent_id is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	sandbox, err := h.manager.CreateSandbox(ctx, req.AgentID)
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeInternal, "failed to create sandbox")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	return c.Status(fiber.StatusCreated).JSON(sandbox)
}

// ListSandboxes returns all sandboxes for the current user
// @Summary List sandboxes
// @Description Returns all sandboxes, optionally filtered by owner
// @Tags Sandboxes
// @Produce json
// @Param owner_id query string false "Filter by owner ID"
// @Success 200 {object} map[string]interface{} "sandboxes and count"
// @Router /sandboxes [get]
func (h *SandboxHandler) ListSandboxes(c *fiber.Ctx) error {
	// For MVP, we'll use a simple owner ID from query parameter
	// In production, this would come from authentication middleware
	ownerID := c.Query("owner_id")
	var ownerIDPtr *string
	if ownerID != "" {
		ownerIDPtr = &ownerID
	}

	sandboxes := h.manager.ListSandboxes(ownerIDPtr)
	return c.JSON(fiber.Map{
		"sandboxes": sandboxes,
		"count":     len(sandboxes),
	})
}

// GetSandbox returns a specific sandbox by ID
// @Summary Get sandbox by ID
// @Description Returns a specific sandbox by its ID
// @Tags Sandboxes
// @Produce json
// @Param id path string true "Sandbox UUID"
// @Success 200 {object} map[string]interface{} "Sandbox details"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 404 {object} ErrorResponse "Sandbox not found"
// @Router /sandboxes/{id} [get]
func (h *SandboxHandler) GetSandbox(c *fiber.Ctx) error {
	id := c.Params("id")
	if id == "" {
		err := errors.NewInvalidInputError("sandbox ID is required")
		return c.Status(errors.HTTPStatus(err)).JSON(errors.ToResponse(err))
	}

	sandbox, err := h.manager.GetSandbox(id)
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeNotFound, "sandbox not found")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	return c.JSON(sandbox)
}

// ClaimSandboxRequest represents the request body for claiming a sandbox
type ClaimSandboxRequest struct {
	OwnerID string `json:"owner_id"`
}

// ClaimSandbox marks a sandbox as owned by a user
// @Summary Claim sandbox ownership
// @Description Marks a sandbox as owned by the specified user
// @Tags Sandboxes
// @Accept json
// @Produce json
// @Param id path string true "Sandbox UUID"
// @Param body body ClaimSandboxRequest true "Claim request"
// @Success 200 {object} map[string]interface{} "Claimed sandbox"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 409 {object} ErrorResponse "Conflict"
// @Router /sandboxes/{id}/claim [post]
func (h *SandboxHandler) ClaimSandbox(c *fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.UserContext(), 10*time.Second)
	defer cancel()

	id := c.Params("id")
	if id == "" {
		err := errors.NewInvalidInputError("sandbox ID is required")
		return c.Status(errors.HTTPStatus(err)).JSON(errors.ToResponse(err))
	}

	var req ClaimSandboxRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := errors.NewInvalidInputError("invalid request body")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	if req.OwnerID == "" {
		appErr := errors.NewInvalidInputError("owner_id is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	sandbox, err := h.manager.ClaimSandbox(ctx, id, req.OwnerID)
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeConflict, "failed to claim sandbox")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	return c.JSON(sandbox)
}

// DeleteSandbox removes a sandbox
// @Summary Delete sandbox
// @Description Deletes a sandbox and terminates the associated K8s Pod
// @Tags Sandboxes
// @Param id path string true "Sandbox UUID"
// @Success 204 "No Content"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 404 {object} ErrorResponse "Sandbox not found"
// @Router /sandboxes/{id} [delete]
func (h *SandboxHandler) DeleteSandbox(c *fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.UserContext(), 30*time.Second)
	defer cancel()

	id := c.Params("id")
	if id == "" {
		err := errors.NewInvalidInputError("sandbox ID is required")
		return c.Status(errors.HTTPStatus(err)).JSON(errors.ToResponse(err))
	}

	if err := h.manager.DeleteSandbox(ctx, id); err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeNotFound, "sandbox not found")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	return c.SendStatus(fiber.StatusNoContent)
}
