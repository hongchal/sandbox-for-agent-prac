package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	_ "github.com/agent-sandbox/platform/docs" // swagger docs
	"github.com/agent-sandbox/platform/internal/agent"
	"github.com/agent-sandbox/platform/internal/billing"
	"github.com/agent-sandbox/platform/internal/config"
	"github.com/agent-sandbox/platform/internal/crypto"
	"github.com/agent-sandbox/platform/internal/database"
	"github.com/agent-sandbox/platform/internal/handler"
	"github.com/agent-sandbox/platform/internal/repository"
	"github.com/agent-sandbox/platform/internal/sandbox"
	"github.com/agent-sandbox/platform/internal/skill"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/swagger"
)

// @title Agent Sandbox Platform API
// @version 1.0
// @description API for managing AI agents in isolated Kubernetes sandboxes
// @host localhost:8080
// @BasePath /api/v1
// @schemes http
func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	// Initialize database connection
	db, err := database.NewDB(cfg.Database.DSN())
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer db.Close()

	// Run migrations
	if err := runMigrations(db); err != nil {
		log.Fatalf("Failed to run migrations: %v", err)
	}

	// Test database connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.Ping(ctx); err != nil {
		log.Fatalf("Failed to ping database: %v", err)
	}
	log.Println("Database connection verified")

	// Initialize encryption (optional - only if ENCRYPTION_KEY is set)
	if err := crypto.Init(); err != nil {
		log.Printf("Warning: encryption not initialized: %v (BYOK disabled)", err)
	}

	// Initialize repositories
	sandboxRepo := repository.NewSandboxRepository(db.DB)
	taskRepo := repository.NewTaskRepository(db.DB)
	convRepo := repository.NewConversationRepository(db.DB)
	billingRepo := repository.NewBillingRepository(db.DB)

	// Initialize agent registry
	registry := agent.NewRegistry()

	// Load agents from agents directory
	projectRoot := findProjectRoot()
	// Try Docker path first (/app/agents), then local dev path
	agentsDir := "agents"
	if _, err := os.Stat(agentsDir); err != nil {
		agentsDir = filepath.Join(projectRoot, "agents")
	}

	if err := registry.LoadAgentsFromDirectory(agentsDir); err != nil {
		log.Printf("Warning: failed to load agents: %v", err)
	}

	// Initialize K8s sandbox manager with repository
	k8sConfig := &sandbox.K8sConfig{
		Namespace:        getEnvOrDefault("SANDBOX_NAMESPACE", "agent-sandbox-workloads"),
		RuntimeClass:     getEnvOrDefault("SANDBOX_RUNTIME_CLASS", ""), // empty = default runtime, "kata" for production
		DefaultImage:     getEnvOrDefault("SANDBOX_DEFAULT_IMAGE", "agent-runtime:latest"),
		AgentWorkerImage: getEnvOrDefault("SANDBOX_AGENT_WORKER_IMAGE", "agent-worker:latest"),
		CPULimit:         "1",
		MemoryLimit:      "512Mi",
		StorageLimit:     "1Gi",
		Labels: map[string]string{
			"app.kubernetes.io/managed-by": "agent-sandbox-platform",
		},
	}

	sandboxManager, err := sandbox.NewManagerWithRepo(sandboxRepo, k8sConfig)
	if err != nil {
		log.Printf("Warning: Failed to initialize K8s sandbox manager: %v", err)
		log.Println("Using in-memory sandbox manager")
		sandboxManager = sandbox.NewManager()
	}

	// Initialize billing components
	pricingCache := billing.NewPricingCache(billingRepo)

	// Initialize agent manager (LangGraphGo-based)
	stepRepo := repository.NewStepRepository(db.DB)
	agentManager := agent.NewAgentManager(registry, sandboxManager, convRepo, billingRepo, stepRepo, taskRepo)

	// Initialize repositories for agents
	agentRepo := repository.NewAgentRepository(db.DB)

	// Initialize skill system
	skillsDir := filepath.Join(projectRoot, "skills")
	if _, err := os.Stat(skillsDir); err != nil {
		// Try Docker path
		if _, err := os.Stat("skills"); err == nil {
			skillsDir = "skills"
		}
	}
	skillLoader := skill.NewLoader(skillsDir)
	skillRepo := repository.NewSkillRepository(db.DB)

	// Initialize handlers with dependencies
	agentHandler := handler.NewAgentHandler(registry, agentRepo)
	sandboxHandler := handler.NewSandboxHandler(sandboxManager)
	taskHandler := handler.NewTaskHandler(sandboxManager, taskRepo, agentManager)
	convHandler := handler.NewConversationHandler(agentManager, convRepo, billingRepo)
	billingHandler := handler.NewBillingHandler(billingRepo)
	adminHandler := handler.NewAdminHandler(billingRepo, pricingCache)

	// Skill handler — uses K8sClient as installer if available
	var skillInstaller handler.SkillInstaller
	if k8sClient := sandboxManager.GetK8sClient(); k8sClient != nil {
		skillInstaller = k8sClient
	}
	skillHandler := handler.NewSkillHandler(skillLoader, skillRepo, skillInstaller)

	// Create Fiber app
	app := fiber.New(fiber.Config{
		AppName:   "Agent Sandbox Platform",
		BodyLimit: 16 * 1024 * 1024, // 16MB — agent callbacks can include large tool outputs
	})

	// Middleware
	app.Use(recover.New())
	app.Use(logger.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins: "*",
		AllowMethods: "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders: "Content-Type,Authorization",
	}))

	// Swagger UI
	app.Get("/swagger/*", swagger.HandlerDefault)

	// Health check
	app.Get("/health", healthCheck)

	// API routes
	api := app.Group("/api/v1")

	// Agent routes
	agents := api.Group("/agents")
	agents.Get("/", agentHandler.ListAgents)
	agents.Post("/", agentHandler.CreateAgent)
	agents.Get("/:id", agentHandler.GetAgent)
	agents.Put("/:id", agentHandler.UpdateAgent)
	agents.Delete("/:id", agentHandler.DeleteAgent)

	// Sandbox routes
	sandboxes := api.Group("/sandboxes")
	sandboxes.Post("/", sandboxHandler.CreateSandbox)
	sandboxes.Get("/", sandboxHandler.ListSandboxes)
	sandboxes.Get("/:id", sandboxHandler.GetSandbox)
	sandboxes.Post("/:id/claim", sandboxHandler.ClaimSandbox)
	sandboxes.Delete("/:id", sandboxHandler.DeleteSandbox)
	sandboxes.Get("/:id/files", sandboxHandler.ListFiles)
	sandboxes.Get("/:id/files/content", sandboxHandler.GetFileContent)
	sandboxes.Get("/:id/files/download", sandboxHandler.DownloadFile)

	// Port forwarding routes
	sandboxes.Post("/:id/ports", sandboxHandler.ExposePort)
	sandboxes.Get("/:id/ports", sandboxHandler.ListExposedPorts)
	sandboxes.Delete("/:id/ports/:port", sandboxHandler.UnexposePort)
	sandboxes.Get("/:id/usage", billingHandler.GetSandboxUsage)

	// Skill routes
	sandboxes.Get("/:id/skills", skillHandler.ListSandboxSkills)
	sandboxes.Post("/:id/skills", skillHandler.InstallSkill)
	sandboxes.Delete("/:id/skills/:name", skillHandler.RemoveSkill)

	// Terminal WebSocket route
	termHandler := handler.NewTerminalHandler(sandboxManager)
	sandboxes.Use("/:id/terminal", termHandler.UpgradeCheck)
	sandboxes.Get("/:id/terminal", termHandler.HandleTerminal())

	// Task routes
	sandboxes.Post("/:id/tasks", taskHandler.CreateTask)
	sandboxes.Get("/:id/tasks", taskHandler.ListTasks)
	tasks := api.Group("/tasks")
	tasks.Get("/:id", taskHandler.GetTask)
	tasks.Get("/:id/logs", taskHandler.GetTaskLogs)

	// Conversation routes
	sandboxes.Post("/:id/conversations", convHandler.CreateConversation)
	sandboxes.Get("/:id/conversations", convHandler.ListConversations)
	conversations := api.Group("/conversations")
	conversations.Post("/:id/messages", convHandler.SendMessage)
	conversations.Get("/:id/messages", convHandler.GetMessages)
	conversations.Get("/:id/status", convHandler.GetSessionStatus)
	conversations.Get("/:id/tools", convHandler.GetTools)
	conversations.Delete("/:id", convHandler.CloseConversation)

	// Autonomous execution routes
	sessions := api.Group("/sessions")
	sessions.Post("/:id/execute", convHandler.ExecuteTask)
	tasks.Post("/:id/stop", convHandler.StopExecution)
	tasks.Get("/:id/steps", convHandler.GetExecutionSteps)

	// Billing / API key routes
	apiKeys := api.Group("/api-keys")
	apiKeys.Post("/", billingHandler.RegisterAPIKey)
	apiKeys.Get("/", billingHandler.ListAPIKeys)
	apiKeys.Delete("/:id", billingHandler.DeleteAPIKey)

	api.Get("/usage", billingHandler.GetUsage)
	api.Get("/usage/limits", billingHandler.GetUsageLimits)
	api.Put("/usage/limits", billingHandler.SetUsageLimits)
	api.Get("/models", billingHandler.ListModels)
	api.Get("/skills", skillHandler.ListAvailableSkills)

	// Internal callback routes (called by agent-worker sidecars, NOT exposed to frontend)
	internalHandler := handler.NewInternalHandler(stepRepo, taskRepo, convRepo, billingRepo, sandboxRepo, agentManager)
	internal := app.Group("/internal")
	internal.Use(handler.ValidateCallbackAuth(sandboxManager))
	internal.Post("/steps", internalHandler.HandleStep)
	internal.Post("/complete", internalHandler.HandleComplete)

	// Admin routes
	admin := api.Group("/admin")
	adminModels := admin.Group("/models")
	adminModels.Get("/", adminHandler.ListModels)
	adminModels.Post("/", adminHandler.AddModel)
	adminModels.Put("/:id", adminHandler.UpdateModelPricing)
	adminModels.Delete("/:id", adminHandler.DisableModel)

	// Start server
	log.Printf("Server starting on port %s", cfg.Server.Port)
	if err := app.Listen(fmt.Sprintf(":%s", cfg.Server.Port)); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}

// runMigrations loads and runs database migrations
func runMigrations(db *database.DB) error {
	// Try multiple paths: Docker (/app/internal/...) then local dev (projectRoot/backend/internal/...)
	projectRoot := findProjectRoot()
	candidates := []string{
		filepath.Join("internal", "database", "migrations"),                         // Docker: /app/internal/...
		filepath.Join(projectRoot, "backend", "internal", "database", "migrations"), // Local dev
	}

	var migrationsDir string
	for _, dir := range candidates {
		if _, err := os.Stat(dir); err == nil {
			migrationsDir = dir
			break
		}
	}
	if migrationsDir == "" {
		log.Println("Warning: migrations directory not found, skipping migrations")
		return nil
	}

	// Read migration files
	files, err := os.ReadDir(migrationsDir)
	if err != nil {
		return fmt.Errorf("failed to read migrations directory: %w", err)
	}

	var migrations []string
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".sql" {
			continue
		}

		migrationPath := filepath.Join(migrationsDir, file.Name())
		content, err := os.ReadFile(migrationPath)
		if err != nil {
			return fmt.Errorf("failed to read migration file %s: %w", file.Name(), err)
		}

		migrations = append(migrations, string(content))
		log.Printf("Loaded migration: %s", file.Name())
	}

	// Run migrations
	if len(migrations) > 0 {
		if err := db.RunMigrations(migrations); err != nil {
			return fmt.Errorf("failed to run migrations: %w", err)
		}
		log.Printf("Successfully ran %d migrations", len(migrations))
	}

	return nil
}

// findProjectRoot finds the project root directory
func findProjectRoot() string {
	// Start from current directory and go up until we find go.mod
	dir, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}

	for {
		goModPath := filepath.Join(dir, "go.mod")
		if _, err := os.Stat(goModPath); err == nil {
			// Found go.mod, go up one level to get backend directory
			return filepath.Dir(dir)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			// Reached root
			break
		}
		dir = parent
	}

	// Fallback: assume we're in the project root
	return filepath.Dir(filepath.Dir(filepath.Dir(os.Args[0])))
}

// healthCheck checks if the server is running.
// Note: This endpoint is at /health (outside /api/v1 prefix), not covered by Swagger.
func healthCheck(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"status": "ok",
	})
}

// getEnvOrDefault returns environment variable or default value
func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
