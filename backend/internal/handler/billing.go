package handler

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/agent-sandbox/platform/internal/crypto"
	apperrors "github.com/agent-sandbox/platform/internal/errors"
	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
)

// BillingHandler handles billing-related API requests
type BillingHandler struct {
	billingRepo *repository.BillingRepository
}

// NewBillingHandler creates a new billing handler
func NewBillingHandler(billingRepo *repository.BillingRepository) *BillingHandler {
	return &BillingHandler{billingRepo: billingRepo}
}

// RegisterAPIKeyRequest represents the request body for registering an API key
type RegisterAPIKeyRequest struct {
	Provider string `json:"provider"`
	APIKey   string `json:"api_key"`
}

// RegisterAPIKey registers a new BYOK API key
// @Summary Register API key (BYOK)
// @Description Register a user-provided API key. The key is encrypted before storage.
// @Tags Billing
// @Accept json
// @Produce json
// @Param body body RegisterAPIKeyRequest true "Register API key request"
// @Success 201 {object} map[string]interface{} "Registered key (masked)"
// @Failure 400 {object} ErrorResponse "Invalid input"
// @Failure 500 {object} ErrorResponse "Internal error"
// @Router /api-keys [post]
func (h *BillingHandler) RegisterAPIKey(c *fiber.Ctx) error {
	var req RegisterAPIKeyRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := apperrors.NewInvalidInputError("invalid request body")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	if req.Provider == "" || req.APIKey == "" {
		appErr := apperrors.NewInvalidInputError("provider and api_key are required")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	// Encrypt the API key
	encrypted, err := crypto.Encrypt(req.APIKey)
	if err != nil {
		appErr := apperrors.NewInternalError("failed to encrypt API key", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	ownerID := "default" // MVP: no auth

	key := &model.UserAPIKey{
		OwnerID:      ownerID,
		Provider:     req.Provider,
		EncryptedKey: encrypted,
		KeyHint:      crypto.KeyHint(req.APIKey),
		IsValid:      true,
	}

	if err := h.billingRepo.SaveAPIKey(c.Context(), key); err != nil {
		appErr := apperrors.NewInternalError("failed to save API key", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	return c.Status(fiber.StatusCreated).JSON(key)
}

// ListAPIKeys lists all API keys for the current user (masked)
// @Summary List API keys
// @Description Returns all registered API keys with masked values
// @Tags Billing
// @Produce json
// @Success 200 {object} map[string]interface{} "api_keys and count"
// @Router /api-keys [get]
func (h *BillingHandler) ListAPIKeys(c *fiber.Ctx) error {
	ownerID := "default"
	keys, err := h.billingRepo.GetAPIKeysByOwner(c.Context(), ownerID)
	if err != nil {
		appErr := apperrors.NewInternalError("failed to list API keys", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	if keys == nil {
		keys = make([]*model.UserAPIKey, 0)
	}
	return c.JSON(fiber.Map{"api_keys": keys, "count": len(keys)})
}

// DeleteAPIKey deletes an API key
// @Summary Delete API key
// @Description Deletes a registered API key
// @Tags Billing
// @Param id path string true "API key UUID"
// @Success 204 "No Content"
// @Router /api-keys/{id} [delete]
func (h *BillingHandler) DeleteAPIKey(c *fiber.Ctx) error {
	id := c.Params("id")
	if err := h.billingRepo.DeleteAPIKey(c.Context(), id); err != nil {
		appErr := apperrors.NewInternalError("failed to delete API key", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// GetUsage returns usage summary
// @Summary Get usage summary
// @Description Returns usage statistics for a given period
// @Tags Billing
// @Produce json
// @Param period query string false "monthly or daily" default(monthly)
// @Success 200 {object} map[string]interface{} "Usage summary"
// @Router /usage [get]
func (h *BillingHandler) GetUsage(c *fiber.Ctx) error {
	ownerID := "default"
	period := c.Query("period", "monthly")

	var from, to time.Time
	now := time.Now()
	if period == "daily" {
		from = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		to = from.AddDate(0, 0, 1)
	} else {
		from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		to = from.AddDate(0, 1, 0)
	}

	totalCost, totalInput, totalOutput, err := h.billingRepo.GetUsageSummary(c.Context(), ownerID, from, to)
	if err != nil {
		appErr := apperrors.NewInternalError("failed to get usage", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	return c.JSON(fiber.Map{
		"total_cost":          totalCost,
		"total_input_tokens":  totalInput,
		"total_output_tokens": totalOutput,
		"period_start":        from,
		"period_end":          to,
	})
}

// GetSandboxUsage returns usage summary for a specific sandbox
func (h *BillingHandler) GetSandboxUsage(c *fiber.Ctx) error {
	sandboxID := strings.Clone(c.Params("id"))
	if sandboxID == "" {
		return c.Status(400).JSON(fiber.Map{"error": "sandbox ID is required"})
	}

	period := c.Query("period", "monthly")
	var from, to time.Time
	now := time.Now()
	if period == "daily" {
		from = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		to = from.AddDate(0, 0, 1)
	} else if period == "all" {
		from = time.Date(2020, 1, 1, 0, 0, 0, 0, now.Location())
		to = now.AddDate(1, 0, 0)
	} else {
		from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		to = from.AddDate(0, 1, 0)
	}

	totalCost, totalInput, totalOutput, err := h.billingRepo.GetSandboxUsageSummary(c.Context(), sandboxID, from, to)
	if err != nil {
		appErr := apperrors.NewInternalError("failed to get sandbox usage", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	return c.JSON(fiber.Map{
		"sandbox_id":          sandboxID,
		"total_cost":          totalCost,
		"total_input_tokens":  totalInput,
		"total_output_tokens": totalOutput,
		"period":              period,
		"period_start":        from,
		"period_end":          to,
	})
}

// GetUsageLimits returns usage limits
// @Summary Get usage limits
// @Tags Billing
// @Produce json
// @Success 200 {object} map[string]interface{} "limits"
// @Router /usage/limits [get]
func (h *BillingHandler) GetUsageLimits(c *fiber.Ctx) error {
	ownerID := "default"
	limits, err := h.billingRepo.GetLimits(c.Context(), ownerID)
	if err != nil {
		appErr := apperrors.NewInternalError("failed to get limits", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	return c.JSON(fiber.Map{"limits": limits})
}

// SetUsageLimitRequest represents the request body for setting a usage limit
type SetUsageLimitRequest struct {
	LimitType string   `json:"limit_type"`
	MaxCost   *float64 `json:"max_cost,omitempty"`
	MaxTokens *int     `json:"max_tokens,omitempty"`
	SandboxID *string  `json:"sandbox_id,omitempty"`
}

// SetUsageLimits sets usage limits
// @Summary Set usage limits
// @Tags Billing
// @Accept json
// @Produce json
// @Param body body SetUsageLimitRequest true "Set limit request"
// @Success 200 {object} map[string]interface{} "Updated limit"
// @Router /usage/limits [put]
func (h *BillingHandler) SetUsageLimits(c *fiber.Ctx) error {
	ownerID := "default"

	var req SetUsageLimitRequest
	if err := c.BodyParser(&req); err != nil {
		appErr := apperrors.NewInvalidInputError("invalid request body")
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	now := time.Now()
	var periodStart, periodEnd time.Time
	if req.LimitType == "daily" {
		periodStart = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		periodEnd = periodStart.AddDate(0, 0, 1)
	} else {
		periodStart = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		periodEnd = periodStart.AddDate(0, 1, 0)
	}

	limit := &model.UsageLimit{
		OwnerID:     ownerID,
		SandboxID:   req.SandboxID,
		LimitType:   req.LimitType,
		MaxCost:     req.MaxCost,
		MaxTokens:   req.MaxTokens,
		PeriodStart: periodStart,
		PeriodEnd:   periodEnd,
	}

	if err := h.billingRepo.SetLimit(c.Context(), limit); err != nil {
		appErr := apperrors.NewInternalError("failed to set limit", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}

	return c.JSON(limit)
}

// ListModels returns all active models with pricing
// @Summary List available models
// @Tags Billing
// @Produce json
// @Success 200 {object} map[string]interface{} "models and count"
// @Router /models [get]
func (h *BillingHandler) ListModels(c *fiber.Ctx) error {
	models, err := h.billingRepo.ListActiveModels(c.Context())
	if err != nil {
		appErr := apperrors.NewInternalError("failed to list models", err)
		return c.Status(apperrors.HTTPStatus(appErr)).JSON(apperrors.ToResponse(appErr))
	}
	if models == nil {
		models = make([]*model.ModelPricing, 0)
	}
	return c.JSON(fiber.Map{"models": models, "count": len(models)})
}
