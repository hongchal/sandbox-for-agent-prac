package handler

import (
	"context"
	"log"
	"regexp"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
	"github.com/agent-sandbox/platform/internal/skill"
	"github.com/gofiber/fiber/v2"
)

// validSkillNameRe validates skill names at the handler level.
var handlerValidSkillName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// SkillInstaller defines the interface for installing/removing skills in sandboxes.
// Implemented by sandbox.K8sClient.
type SkillInstaller interface {
	InstallSkill(ctx context.Context, sandboxID string, skillName string, skillDir string) error
	RemoveSkill(ctx context.Context, sandboxID string, skillName string) error
}

// SkillHandler handles skill-related API requests.
type SkillHandler struct {
	loader    *skill.Loader
	repo      *repository.SkillRepository
	installer SkillInstaller
}

// NewSkillHandler creates a new SkillHandler.
func NewSkillHandler(loader *skill.Loader, repo *repository.SkillRepository, installer SkillInstaller) *SkillHandler {
	return &SkillHandler{
		loader:    loader,
		repo:      repo,
		installer: installer,
	}
}

// SkillResponse is returned for individual skill items.
type SkillResponse struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Installed   bool   `json:"installed"`
	Status      string `json:"status,omitempty"` // installing, installed, failed
}

// ListAvailableSkills returns all skills available in the platform.
// GET /api/skills
func (h *SkillHandler) ListAvailableSkills(c *fiber.Ctx) error {
	skills, err := h.loader.LoadAll()
	if err != nil {
		log.Printf("[SkillHandler] Failed to load skills: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load skills",
		})
	}

	result := make([]SkillResponse, 0, len(skills))
	for _, s := range skills {
		result = append(result, SkillResponse{
			Name:        s.Name,
			Description: s.Description,
		})
	}

	return c.JSON(fiber.Map{"skills": result})
}

// ListSandboxSkills returns skills installed in a specific sandbox.
// GET /api/sandboxes/:id/skills
func (h *SkillHandler) ListSandboxSkills(c *fiber.Ctx) error {
	sandboxID := c.Params("id")

	// Get all available skills
	available, err := h.loader.LoadAll()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load skills: " + err.Error(),
		})
	}

	// Get installed skills for this sandbox
	installed, err := h.repo.ListBySandbox(c.UserContext(), sandboxID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to query installed skills: " + err.Error(),
		})
	}

	// Build lookup map
	installedMap := make(map[string]model.SandboxSkill)
	for _, s := range installed {
		installedMap[s.SkillName] = s
	}

	// Merge: available + installed status
	result := make([]SkillResponse, 0, len(available))
	for _, avail := range available {
		resp := SkillResponse{
			Name:        avail.Name,
			Description: avail.Description,
		}
		if inst, ok := installedMap[avail.Name]; ok {
			resp.Installed = inst.Status == model.SkillStatusInstalled
			resp.Status = string(inst.Status)
		}
		result = append(result, resp)
	}

	return c.JSON(fiber.Map{"skills": result})
}

// InstallSkillRequest is the body for installing a skill.
type InstallSkillRequest struct {
	SkillName string `json:"skill_name"`
}

// InstallSkill installs a skill into a sandbox.
// POST /api/sandboxes/:id/skills
func (h *SkillHandler) InstallSkill(c *fiber.Ctx) error {
	sandboxID := c.Params("id")

	var req InstallSkillRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if req.SkillName == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "skill_name is required",
		})
	}

	// Verify skill exists
	skillDef, err := h.loader.GetSkill(req.SkillName)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Skill not found: " + req.SkillName,
		})
	}

	// Check if already installed
	existing, err := h.repo.GetByName(c.UserContext(), sandboxID, req.SkillName)
	if err != nil {
		log.Printf("[SkillHandler] Warning: failed to check existing skill: %v", err)
	}
	if existing != nil && existing.Status == model.SkillStatusInstalled {
		return c.JSON(fiber.Map{
			"message": "Skill already installed",
			"skill":   SkillResponse{Name: req.SkillName, Description: skillDef.Description, Installed: true, Status: "installed"},
		})
	}

	// Record as installing
	if err := h.repo.Create(c.UserContext(), sandboxID, req.SkillName, model.SkillStatusInstalling); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to record skill installation: " + err.Error(),
		})
	}

	// Check if K8s installer is available
	if h.installer == nil {
		// No K8s installer: mark as installed immediately (files-only mode)
		if err := h.repo.UpdateStatus(c.UserContext(), sandboxID, req.SkillName, model.SkillStatusInstalled); err != nil {
			log.Printf("[SkillHandler] Warning: failed to update status: %v", err)
		}
		return c.JSON(fiber.Map{
			"message": "Skill registered (no K8s available)",
			"skill":   SkillResponse{Name: req.SkillName, Description: skillDef.Description, Installed: true, Status: "installed"},
		})
	}

	// Install asynchronously (copy files to pod)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		err := h.installer.InstallSkill(ctx, sandboxID, req.SkillName, skillDef.Path)
		if err != nil {
			log.Printf("[SkillHandler] Failed to install skill %q in sandbox %s: %v", req.SkillName, sandboxID, err)
			_ = h.repo.UpdateStatus(ctx, sandboxID, req.SkillName, model.SkillStatusFailed)
			return
		}

		_ = h.repo.UpdateStatus(ctx, sandboxID, req.SkillName, model.SkillStatusInstalled)
		log.Printf("[SkillHandler] Installed skill %q in sandbox %s", req.SkillName, sandboxID)
	}()

	return c.Status(fiber.StatusAccepted).JSON(fiber.Map{
		"message": "Skill installation started",
		"skill":   SkillResponse{Name: req.SkillName, Description: skillDef.Description, Installed: false, Status: "installing"},
	})
}

// RemoveSkill removes a skill from a sandbox.
// DELETE /api/sandboxes/:id/skills/:name
func (h *SkillHandler) RemoveSkill(c *fiber.Ctx) error {
	sandboxID := c.Params("id")
	skillName := c.Params("name")

	if skillName == "" || !handlerValidSkillName.MatchString(skillName) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "invalid skill name",
		})
	}

	ctx, cancel := context.WithTimeout(c.UserContext(), 30*time.Second)
	defer cancel()

	// Remove files from pod (if K8s installer available)
	if h.installer != nil {
		if err := h.installer.RemoveSkill(ctx, sandboxID, skillName); err != nil {
			log.Printf("[SkillHandler] Warning: failed to remove skill files: %v", err)
			// Continue to remove DB record even if pod cleanup fails
		}
	}

	// Remove DB record
	if err := h.repo.Delete(c.UserContext(), sandboxID, skillName); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to remove skill record: " + err.Error(),
		})
	}

	return c.JSON(fiber.Map{
		"message": "Skill removed",
	})
}
