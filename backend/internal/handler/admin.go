package handler

import (
	"github.com/gofiber/fiber/v2"

	"github.com/agent-sandbox/platform/internal/billing"
	apperrors "github.com/agent-sandbox/platform/internal/errors"
	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
)

// AdminHandler handles admin API requests
type AdminHandler struct {
	billingRepo  *repository.BillingRepository
	pricingCache *billing.PricingCache
}

// NewAdminHandler creates a new admin handler
func NewAdminHandler(billingRepo *repository.BillingRepository, pricingCache *billing.PricingCache) *AdminHandler {
	return &AdminHandler{
		billingRepo:  billingRepo,
		pricingCache: pricingCache,
	}
}

// ListModels returns all models including inactive ones
// @Summary List all models (admin)
// @Tags Admin
// @Produce json
// @Success 200 {object} map[string]interface{} "models and count"
// @Router /admin/models [get]
func (h *AdminHandler) ListModels(c *fiber.Ctx) error {
	models, err := h.billingRepo.ListAllModels(c.Context())
	if err != nil {
		appErr := apperrors.NewInternalError("failed to list models", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	if models == nil {
		models = make([]*model.ModelPricing, 0)
	}
	return c.JSON(fiber.Map{"models": models, "count": len(models)})
}

// AddModelRequest represents the request body for adding a model
type AddModelRequest struct {
	Provider          string  `json:"provider"`
	ModelName         string  `json:"model_name"`
	DisplayName       string  `json:"display_name"`
	InputPer1MTokens  float64 `json:"input_per_1m_tokens"`
	OutputPer1MTokens float64 `json:"output_per_1m_tokens"`
}

// AddModel adds a new model with pricing
// @Summary Add model
// @Tags Admin
// @Accept json
// @Produce json
// @Param body body AddModelRequest true "Add model request"
// @Success 201 {object} map[string]interface{} "Created model"
// @Router /admin/models [post]
func (h *AdminHandler) AddModel(c *fiber.Ctx) error {
	var req AddModelRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := apperrors.NewInvalidInputError("invalid request body")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	pricing := &model.ModelPricing{
		Provider:          req.Provider,
		ModelName:         req.ModelName,
		DisplayName:       req.DisplayName,
		InputPer1MTokens:  req.InputPer1MTokens,
		OutputPer1MTokens: req.OutputPer1MTokens,
		IsActive:          true,
	}

	if err := h.billingRepo.UpsertModelPricing(c.Context(), pricing); err != nil {
		appErr := apperrors.NewInternalError("failed to add model", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	h.pricingCache.Invalidate()
	return c.Status(fiber.StatusCreated).JSON(pricing)
}

// UpdateModelPricingRequest represents the request body for updating pricing
type UpdateModelPricingRequest struct {
	InputPer1MTokens  float64 `json:"input_per_1m_tokens"`
	OutputPer1MTokens float64 `json:"output_per_1m_tokens"`
}

// UpdateModelPricing updates pricing for a specific model
// @Summary Update model pricing
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Model pricing UUID"
// @Param body body UpdateModelPricingRequest true "Update pricing request"
// @Success 200 {object} map[string]interface{} "Updated"
// @Router /admin/models/{id} [put]
func (h *AdminHandler) UpdateModelPricing(c *fiber.Ctx) error {
	id := c.Params("id")

	var req UpdateModelPricingRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := apperrors.NewInvalidInputError("invalid request body")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	if err := h.billingRepo.UpdateModelPricing(c.Context(), id, req.InputPer1MTokens, req.OutputPer1MTokens); err != nil {
		appErr := apperrors.NewInternalError("failed to update pricing", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	h.pricingCache.Invalidate()
	return c.JSON(fiber.Map{"status": "updated"})
}

// DisableModel disables a model (soft delete)
// @Summary Disable model
// @Tags Admin
// @Param id path string true "Model pricing UUID"
// @Success 204 "No Content"
// @Router /admin/models/{id} [delete]
func (h *AdminHandler) DisableModel(c *fiber.Ctx) error {
	id := c.Params("id")

	if err := h.billingRepo.DisableModel(c.Context(), id); err != nil {
		appErr := apperrors.NewInternalError("failed to disable model", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	h.pricingCache.Invalidate()
	return c.SendStatus(fiber.StatusNoContent)
}
