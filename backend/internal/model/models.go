package model

import "time"

// AgentStatus represents the status of an agent template
type AgentStatus string

const (
	AgentStatusActive   AgentStatus = "active"
	AgentStatusInactive AgentStatus = "inactive"
)

// SandboxStatus represents the status of a sandbox
type SandboxStatus string

const (
	SandboxStatusCreating SandboxStatus = "creating"
	SandboxStatusRunning  SandboxStatus = "running"
	SandboxStatusStopped  SandboxStatus = "stopped"
	SandboxStatusOwned    SandboxStatus = "owned"
)

// BillingMode represents how an LLM call is billed
type BillingMode string

const (
	BillingModeBYOK     BillingMode = "byok"
	BillingModePlatform BillingMode = "platform"
)

// TaskStatus represents the status of a task
type TaskStatus string

const (
	TaskStatusPending     TaskStatus = "pending"
	TaskStatusRunning     TaskStatus = "running"
	TaskStatusCompleted   TaskStatus = "completed"
	TaskStatusFailed      TaskStatus = "failed"
	TaskStatusInterrupted TaskStatus = "interrupted"
)

// ExecutionStep represents a single step in autonomous agent execution
type ExecutionStep struct {
	ID         string    `json:"id" db:"id"`
	TaskID     string    `json:"task_id" db:"task_id"`
	SessionID  *string   `json:"session_id,omitempty" db:"session_id"`
	StepNumber int       `json:"step_number" db:"step_number"`
	StepType   string    `json:"step_type" db:"step_type"` // thought, action, observation, error, finish, interrupted
	ToolName   *string   `json:"tool_name,omitempty" db:"tool_name"`
	ToolInput  *string   `json:"tool_input,omitempty" db:"tool_input"`
	ToolOutput *string   `json:"tool_output,omitempty" db:"tool_output"`
	Content    *string   `json:"content,omitempty" db:"content"`
	DurationMs *int      `json:"duration_ms,omitempty" db:"duration_ms"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
}

// Agent represents an agent template
type Agent struct {
	ID          string      `json:"id" db:"id"`
	Name        string      `json:"name" db:"name"`
	Description string      `json:"description" db:"description"`
	Version     string      `json:"version" db:"version"`
	Status      AgentStatus `json:"status" db:"status"`
	OwnerID     *string     `json:"owner_id,omitempty" db:"owner_id"` // nil = system template
	Spec        AgentSpec   `json:"spec" db:"spec"`
	CreatedAt   time.Time   `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at" db:"updated_at"`
}

// AgentSpec contains the agent configuration
type AgentSpec struct {
	LLM          LLMConfig     `json:"llm" yaml:"llm"`
	SystemPrompt string        `json:"system_prompt" yaml:"system_prompt"`
	Tools        []Tool        `json:"tools" yaml:"tools"`
	Runtime      RuntimeConfig `json:"runtime" yaml:"runtime"`
}

// LLMConfig contains LLM provider configuration
type LLMConfig struct {
	Provider string `json:"provider" yaml:"provider"`
	Model    string `json:"model" yaml:"model"`
}

// Tool represents an available tool for the agent
type Tool struct {
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description" yaml:"description"`
	Type        string `json:"type" yaml:"type"`
}

// RuntimeConfig contains runtime configuration
type RuntimeConfig struct {
	Image     string         `json:"image" yaml:"image"`
	Resources ResourceConfig `json:"resources" yaml:"resources"`
}

// ResourceConfig contains resource limits
type ResourceConfig struct {
	CPU    string `json:"cpu" yaml:"cpu"`
	Memory string `json:"memory" yaml:"memory"`
}

// Sandbox represents a sandbox instance
type Sandbox struct {
	ID           string        `json:"id" db:"id"`
	AgentID      string        `json:"agent_id" db:"agent_id"`
	OwnerID      *string       `json:"owner_id,omitempty" db:"owner_id"` // nil means public/shared
	Status       SandboxStatus `json:"status" db:"status"`
	CPULimit     string        `json:"cpu_limit" db:"cpu_limit"`         // e.g. "1", "2", "0.5"
	MemoryLimit  string        `json:"memory_limit" db:"memory_limit"`   // e.g. "512Mi", "1Gi"
	StorageLimit string        `json:"storage_limit" db:"storage_limit"` // e.g. "1Gi", "5Gi"
	CreatedAt    time.Time     `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at" db:"updated_at"`
}

// Task represents a task executed in a sandbox
type Task struct {
	ID          string                 `json:"id" db:"id"`
	SandboxID   string                 `json:"sandbox_id" db:"sandbox_id"`
	AgentID     string                 `json:"agent_id" db:"agent_id"`
	Name        string                 `json:"name" db:"name"`
	Description string                 `json:"description" db:"description"`
	Status      TaskStatus             `json:"status" db:"status"`
	Result      map[string]interface{} `json:"result,omitempty" db:"result"`
	CreatedAt   time.Time              `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at" db:"updated_at"`
}

// --- Conversation ---

// SessionStatus represents the status of a conversation session
type SessionStatus string

const (
	SessionStatusActive SessionStatus = "active"
	SessionStatusClosed SessionStatus = "closed"
)

// ConversationSession represents a chat session with an agent
type ConversationSession struct {
	ID            string        `json:"id" db:"id"`
	SandboxID     string        `json:"sandbox_id" db:"sandbox_id"`
	AgentID       string        `json:"agent_id" db:"agent_id"`
	Title         *string       `json:"title,omitempty" db:"title"`
	Status        SessionStatus `json:"status" db:"status"`
	ModelProvider string        `json:"model_provider" db:"model_provider"`
	ModelName     string        `json:"model_name" db:"model_name"`
	BillingMode   BillingMode   `json:"billing_mode" db:"billing_mode"`
	CreatedAt     time.Time     `json:"created_at" db:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at" db:"updated_at"`
}

// ConversationMessage represents a single message in a conversation (permanent audit log)
type ConversationMessage struct {
	ID         string                 `json:"id" db:"id"`
	SessionID  string                 `json:"session_id" db:"session_id"`
	TaskID     *string                `json:"task_id,omitempty" db:"task_id"`
	Role       string                 `json:"role" db:"role"`
	Content    string                 `json:"content" db:"content"`
	ToolCalls  map[string]interface{} `json:"tool_calls,omitempty" db:"tool_calls"`
	TokenUsage map[string]interface{} `json:"token_usage,omitempty" db:"token_usage"`
	Cost       float64                `json:"cost" db:"cost"`
	CreatedAt  time.Time              `json:"created_at" db:"created_at"`
}

// --- Billing ---

// UserAPIKey represents a user-provided API key (BYOK)
type UserAPIKey struct {
	ID           string    `json:"id" db:"id"`
	OwnerID      string    `json:"owner_id" db:"owner_id"`
	Provider     string    `json:"provider" db:"provider"`
	EncryptedKey string    `json:"-" db:"encrypted_key"`
	KeyHint      string    `json:"key_hint" db:"key_hint"`
	IsValid      bool      `json:"is_valid" db:"is_valid"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time `json:"updated_at" db:"updated_at"`
}

// ModelPricing represents the pricing for an LLM model
type ModelPricing struct {
	ID                string    `json:"id" db:"id"`
	Provider          string    `json:"provider" db:"provider"`
	ModelName         string    `json:"model_name" db:"model_name"`
	DisplayName       string    `json:"display_name" db:"display_name"`
	InputPer1MTokens  float64   `json:"input_per_1m_tokens" db:"input_per_1m_tokens"`
	OutputPer1MTokens float64   `json:"output_per_1m_tokens" db:"output_per_1m_tokens"`
	IsActive          bool      `json:"is_active" db:"is_active"`
	UpdatedAt         time.Time `json:"updated_at" db:"updated_at"`
}

// UsageRecord represents a single LLM call usage record (audit)
type UsageRecord struct {
	ID           string      `json:"id" db:"id"`
	SessionID    string      `json:"session_id" db:"session_id"`
	SandboxID    string      `json:"sandbox_id" db:"sandbox_id"`
	OwnerID      string      `json:"owner_id" db:"owner_id"`
	Provider     string      `json:"provider" db:"provider"`
	Model        string      `json:"model" db:"model"`
	BillingMode  BillingMode `json:"billing_mode" db:"billing_mode"`
	InputTokens  int         `json:"input_tokens" db:"input_tokens"`
	OutputTokens int         `json:"output_tokens" db:"output_tokens"`
	Cost         float64     `json:"cost" db:"cost"`
	CreatedAt    time.Time   `json:"created_at" db:"created_at"`
}

// --- Skills ---

// SkillStatus represents the installation status of a skill
type SkillInstallStatus string

const (
	SkillStatusInstalling SkillInstallStatus = "installing"
	SkillStatusInstalled  SkillInstallStatus = "installed"
	SkillStatusFailed     SkillInstallStatus = "failed"
)

// SkillDefinition represents an available skill (loaded from skills/ directory)
type SkillDefinition struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"-"` // Filesystem path (not exposed to API)
}

// SandboxSkill represents a skill installed in a sandbox
type SandboxSkill struct {
	ID          string             `json:"id" db:"id"`
	SandboxID   string             `json:"sandbox_id" db:"sandbox_id"`
	SkillName   string             `json:"skill_name" db:"skill_name"`
	Status      SkillInstallStatus `json:"status" db:"status"`
	InstalledAt time.Time          `json:"installed_at" db:"installed_at"`
}

// UsageLimit represents a configurable usage limit
type UsageLimit struct {
	ID            string    `json:"id" db:"id"`
	OwnerID       string    `json:"owner_id" db:"owner_id"`
	SandboxID     *string   `json:"sandbox_id,omitempty" db:"sandbox_id"`
	LimitType     string    `json:"limit_type" db:"limit_type"`
	MaxCost       *float64  `json:"max_cost,omitempty" db:"max_cost"`
	MaxTokens     *int      `json:"max_tokens,omitempty" db:"max_tokens"`
	CurrentCost   float64   `json:"current_cost" db:"current_cost"`
	CurrentTokens int       `json:"current_tokens" db:"current_tokens"`
	PeriodStart   time.Time `json:"period_start" db:"period_start"`
	PeriodEnd     time.Time `json:"period_end" db:"period_end"`
	CreatedAt     time.Time `json:"created_at" db:"created_at"`
	UpdatedAt     time.Time `json:"updated_at" db:"updated_at"`
}
