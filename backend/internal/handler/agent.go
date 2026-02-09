package handler

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/agent-sandbox/platform/internal/agent"
	"github.com/agent-sandbox/platform/internal/errors"
	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
)

// AgentHandler handles agent-related API requests
type AgentHandler struct {
	registry  *agent.Registry
	agentRepo *repository.AgentRepository
}

// NewAgentHandler creates a new agent handler
func NewAgentHandler(registry *agent.Registry, agentRepo *repository.AgentRepository) *AgentHandler {
	return &AgentHandler{
		registry:  registry,
		agentRepo: agentRepo,
	}
}

// ListAgents returns all available agents (system templates from registry + user-created from DB)
// @Summary List all agents
// @Description Returns system templates and user-created agents
// @Tags Agents
// @Produce json
// @Success 200 {object} map[string]interface{} "agents and count"
// @Router /agents [get]
func (h *AgentHandler) ListAgents(c *fiber.Ctx) error {
	// System templates from registry (YAML files)
	systemAgents := h.registry.ListAgents()

	// User-created agents from DB
	ownerID := "default" // MVP: no auth
	dbAgents, err := h.agentRepo.List(c.Context(), &ownerID)
	if err != nil {
		dbAgents = []*model.Agent{}
	}

	// Merge: system templates first, then user-created
	allAgents := make([]*model.Agent, 0, len(systemAgents)+len(dbAgents))
	allAgents = append(allAgents, systemAgents...)

	// Add DB agents that aren't duplicates of system agents
	systemIDs := make(map[string]bool)
	for _, a := range systemAgents {
		systemIDs[a.ID] = true
	}
	for _, a := range dbAgents {
		if !systemIDs[a.ID] {
			allAgents = append(allAgents, a)
		}
	}

	return c.JSON(fiber.Map{
		"agents": allAgents,
		"count":  len(allAgents),
	})
}

// GetAgent returns a specific agent by ID
// @Summary Get agent by ID
// @Tags Agents
// @Produce json
// @Param id path string true "Agent ID"
// @Success 200 {object} map[string]interface{} "Agent details"
// @Failure 404 {object} ErrorResponse "Agent not found"
// @Router /agents/{id} [get]
func (h *AgentHandler) GetAgent(c *fiber.Ctx) error {
	id := c.Params("id")
	if id == "" {
		err := errors.NewInvalidInputError("agent ID is required")
		return c.Status(errors.HTTPStatus(err)).JSON(errors.ToResponse(err))
	}

	// Try registry first (system templates)
	if agentModel, err := h.registry.GetAgent(id); err == nil {
		return c.JSON(agentModel)
	}

	// Try DB (user-created)
	agentModel, err := h.agentRepo.GetByID(c.Context(), id)
	if err != nil || agentModel == nil {
		appErr := errors.NewNotFoundError("agent", id)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	return c.JSON(agentModel)
}

// CreateAgentRequest represents the request body for creating an agent
type CreateAgentRequest struct {
	Name         string       `json:"name"`
	Description  string       `json:"description"`
	SystemPrompt string       `json:"system_prompt"`
	Provider     string       `json:"provider"`
	ModelName    string       `json:"model_name"`
	Tools        []model.Tool `json:"tools"`
	CPU          string       `json:"cpu"`
	Memory       string       `json:"memory"`
}

// CreateAgent creates a new user-defined agent
// @Summary Create agent
// @Description Creates a new user-defined agent
// @Tags Agents
// @Accept json
// @Produce json
// @Param body body CreateAgentRequest true "Create agent request"
// @Success 201 {object} map[string]interface{} "Created agent"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Router /agents [post]
func (h *AgentHandler) CreateAgent(c *fiber.Ctx) error {
	var req CreateAgentRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := errors.NewInvalidInputError("invalid request body")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	if req.Name == "" {
		appErr := errors.NewInvalidInputError("name is required")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	ownerID := "default" // MVP: no auth
	cpu := req.CPU
	if cpu == "" {
		cpu = "1"
	}
	memory := req.Memory
	if memory == "" {
		memory = "512Mi"
	}

	agentModel := &model.Agent{
		ID:          uuid.New().String(),
		Name:        req.Name,
		Description: req.Description,
		Version:     "1.0.0",
		Status:      model.AgentStatusActive,
		OwnerID:     &ownerID,
		Spec: model.AgentSpec{
			LLM: model.LLMConfig{
				Provider: req.Provider,
				Model:    req.ModelName,
			},
			SystemPrompt: req.SystemPrompt,
			Tools:        req.Tools,
			Runtime: model.RuntimeConfig{
				Image: "agent-runtime:latest",
				Resources: model.ResourceConfig{
					CPU:    cpu,
					Memory: memory,
				},
			},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := h.agentRepo.Create(c.Context(), agentModel); err != nil {
		appErr := errors.NewInternalError("failed to create agent", err)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	// Register in memory registry for immediate use
	h.registry.Register(agentModel)

	return c.Status(fiber.StatusCreated).JSON(agentModel)
}

// UpdateAgent updates an existing agent
// @Summary Update agent
// @Tags Agents
// @Accept json
// @Produce json
// @Param id path string true "Agent ID"
// @Param body body CreateAgentRequest true "Update agent request"
// @Success 200 {object} map[string]interface{} "Updated agent"
// @Router /agents/{id} [put]
func (h *AgentHandler) UpdateAgent(c *fiber.Ctx) error {
	id := c.Params("id")

	existing, err := h.agentRepo.GetByID(c.Context(), id)
	if err != nil || existing == nil {
		appErr := errors.NewNotFoundError("agent", id)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	var req CreateAgentRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := errors.NewInvalidInputError("invalid request body")
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	if req.Name != "" {
		existing.Name = req.Name
	}
	if req.Description != "" {
		existing.Description = req.Description
	}
	if req.SystemPrompt != "" {
		existing.Spec.SystemPrompt = req.SystemPrompt
	}
	if req.Provider != "" {
		existing.Spec.LLM.Provider = req.Provider
	}
	if req.ModelName != "" {
		existing.Spec.LLM.Model = req.ModelName
	}
	if req.Tools != nil {
		existing.Spec.Tools = req.Tools
	}

	if err := h.agentRepo.Update(c.Context(), existing); err != nil {
		appErr := errors.NewInternalError("failed to update agent", err)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	// Update registry
	h.registry.Register(existing)

	return c.JSON(existing)
}

// DeleteAgent deletes an agent
// @Summary Delete agent
// @Tags Agents
// @Param id path string true "Agent ID"
// @Success 204 "No Content"
// @Router /agents/{id} [delete]
func (h *AgentHandler) DeleteAgent(c *fiber.Ctx) error {
	id := c.Params("id")

	if err := h.agentRepo.Delete(c.Context(), id); err != nil {
		appErr := errors.NewInternalError("failed to delete agent", err)
		return c.Status(errors.HTTPStatus(appErr)).JSON(errors.ToResponse(appErr))
	}

	// Also remove from in-memory registry
	h.registry.Unregister(id)

	return c.SendStatus(fiber.StatusNoContent)
}
