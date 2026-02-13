package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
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
	AgentID      string `json:"agent_id"`
	CPULimit     string `json:"cpu_limit,omitempty"`     // e.g. "0.5", "1", "2" (default: "1")
	MemoryLimit  string `json:"memory_limit,omitempty"`  // e.g. "256Mi", "512Mi", "1Gi" (default: "512Mi")
	StorageLimit string `json:"storage_limit,omitempty"` // e.g. "1Gi", "5Gi", "10Gi" (default: "1Gi")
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

	sb, err := h.manager.CreateSandbox(ctx, req.AgentID, &sandbox.ResourceOptions{
		CPULimit:     req.CPULimit,
		MemoryLimit:  req.MemoryLimit,
		StorageLimit: req.StorageLimit,
	})
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeInternal, "failed to create sandbox")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	return c.Status(fiber.StatusCreated).JSON(sb)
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
	id := strings.Clone(c.Params("id"))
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

	id := strings.Clone(c.Params("id"))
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

	id := strings.Clone(c.Params("id"))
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

// FileEntry represents a file or directory in the sandbox
type FileEntry struct {
	Name  string `json:"name"`
	Type  string `json:"type"` // "file" or "dir"
	Size  string `json:"size"`
	Perms string `json:"permissions"`
}

// ListFiles lists files in a sandbox directory
// @Summary List files in sandbox
// @Description Lists files and directories at the specified path inside the sandbox
// @Tags Sandboxes
// @Produce json
// @Param id path string true "Sandbox UUID"
// @Param path query string false "Directory path (default: /workspace)"
// @Success 200 {object} map[string]interface{} "File listing"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 404 {object} ErrorResponse "Sandbox not found"
// @Router /sandboxes/{id}/files [get]
func (h *SandboxHandler) ListFiles(c *fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.UserContext(), 10*time.Second)
	defer cancel()

	id := strings.Clone(c.Params("id"))
	if id == "" {
		appErr := errors.NewInvalidInputError("sandbox ID is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	dirPath := c.Query("path", "/workspace")

	// ls -la with JSON-friendly output: type, permissions, size, name
	// Using stat-based approach for reliable parsing
	cmd := []string{"sh", "-c",
		`ls -la "` + dirPath + `" | tail -n +2 | awk '{
			type = (substr($1,1,1) == "d") ? "dir" : "file";
			printf "{\"name\":\"%s\",\"type\":\"%s\",\"size\":\"%s\",\"permissions\":\"%s\"}\n", $NF, type, $5, $1
		}'`,
	}

	output, err := h.manager.ExecInSandbox(ctx, id, cmd)
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeInternal, "failed to list files")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	// Parse each line as a FileEntry
	var files []FileEntry
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		var entry FileEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue // skip unparseable lines
		}
		// Skip . and ..
		if entry.Name == "." || entry.Name == ".." {
			continue
		}
		files = append(files, entry)
	}

	if files == nil {
		files = []FileEntry{}
	}

	return c.JSON(fiber.Map{
		"path":  dirPath,
		"files": files,
		"count": len(files),
	})
}

// GetFileContent returns the content of a file in the sandbox
// @Summary Get file content from sandbox
// @Description Returns the content of a file at the specified path inside the sandbox
// @Tags Sandboxes
// @Produce json
// @Param id path string true "Sandbox UUID"
// @Param path query string true "File path"
// @Success 200 {object} map[string]interface{} "File content"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 404 {object} ErrorResponse "Sandbox or file not found"
// @Router /sandboxes/{id}/files/content [get]
func (h *SandboxHandler) GetFileContent(c *fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.UserContext(), 10*time.Second)
	defer cancel()

	id := strings.Clone(c.Params("id"))
	if id == "" {
		appErr := errors.NewInvalidInputError("sandbox ID is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	filePath := c.Query("path")
	if filePath == "" {
		appErr := errors.NewInvalidInputError("path query parameter is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	cmd := []string{"cat", filePath}
	content, err := h.manager.ExecInSandbox(ctx, id, cmd)
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeNotFound, "file not found or not readable")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	return c.JSON(fiber.Map{
		"path":    filePath,
		"content": content,
	})
}

// DownloadFile downloads a file from the sandbox as a binary response.
// GET /api/v1/sandboxes/:id/files/download?path=/workspace/result.pdf
func (h *SandboxHandler) DownloadFile(c *fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.UserContext(), 30*time.Second)
	defer cancel()

	id := strings.Clone(c.Params("id"))
	if id == "" {
		appErr := errors.NewInvalidInputError("sandbox ID is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	filePath := c.Query("path")
	if filePath == "" {
		appErr := errors.NewInvalidInputError("path query parameter is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	// Security: path must be under /workspace and not contain ..
	cleanPath := filepath.Clean(filePath)
	if !strings.HasPrefix(cleanPath, "/workspace/") {
		appErr := errors.NewInvalidInputError("path must be under /workspace/")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	data, filename, err := h.manager.DownloadFile(ctx, id, cleanPath)
	if err != nil {
		appErr := errors.ToAppError(err, errors.ErrorCodeNotFound, "file not found or not readable")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	// Determine Content-Type (basic detection)
	contentType := "application/octet-stream"
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".pdf"):
		contentType = "application/pdf"
	case strings.HasSuffix(lower, ".png"):
		contentType = "image/png"
	case strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg"):
		contentType = "image/jpeg"
	case strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm"):
		contentType = "text/html"
	case strings.HasSuffix(lower, ".json"):
		contentType = "application/json"
	case strings.HasSuffix(lower, ".txt") || strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".csv"):
		contentType = "text/plain"
	case strings.HasSuffix(lower, ".zip"):
		contentType = "application/zip"
	case strings.HasSuffix(lower, ".pptx"):
		contentType = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case strings.HasSuffix(lower, ".docx"):
		contentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case strings.HasSuffix(lower, ".xlsx"):
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}

	// Set response headers for file download
	c.Set("Content-Type", contentType)
	c.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(cleanPath)))
	c.Set("Content-Length", fmt.Sprintf("%d", len(data)))

	return c.Send(data)
}

// ExposePort creates a NodePort Service to expose a sandbox pod's port
func (h *SandboxHandler) ExposePort(c *fiber.Ctx) error {
	id := strings.Clone(c.Params("id"))
	if id == "" {
		return c.Status(400).JSON(fiber.Map{"error": "sandbox ID is required"})
	}

	var req struct {
		Port int `json:"port"`
	}
	if err := c.BodyParser(&req); err != nil || req.Port <= 0 || req.Port > 65535 {
		return c.Status(400).JSON(fiber.Map{"error": "valid port number (1-65535) is required"})
	}

	info, err := h.manager.ExposePort(c.Context(), id, req.Port)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}

	return c.Status(201).JSON(info)
}

// UnexposePort removes a port exposure
func (h *SandboxHandler) UnexposePort(c *fiber.Ctx) error {
	id := strings.Clone(c.Params("id"))
	portStr := strings.Clone(c.Params("port"))

	var port int
	if _, err := fmt.Sscanf(portStr, "%d", &port); err != nil || port <= 0 {
		return c.Status(400).JSON(fiber.Map{"error": "valid port number is required"})
	}

	if err := h.manager.UnexposePort(c.Context(), id, port); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}

	return c.SendStatus(204)
}

// ListExposedPorts returns all exposed ports for a sandbox
func (h *SandboxHandler) ListExposedPorts(c *fiber.Ctx) error {
	id := strings.Clone(c.Params("id"))
	if id == "" {
		return c.Status(400).JSON(fiber.Map{"error": "sandbox ID is required"})
	}

	ports, err := h.manager.ListExposedPorts(c.Context(), id)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	if ports == nil {
		ports = make([]sandbox.PortForwardInfo, 0)
	}

	return c.JSON(ports)
}
