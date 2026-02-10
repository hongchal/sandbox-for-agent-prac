package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/anthropic"
	"github.com/tmc/langchaingo/llms/openai"
)

// WorkerHandler manages the HTTP endpoints for the agent-worker.
type WorkerHandler struct {
	mu       sync.RWMutex
	state    string // "idle", "processing"
	cancel   context.CancelFunc
	workDir  string
	resultCh chan *ExecutionResult
}

// NewWorkerHandler creates a new handler with the given work directory.
func NewWorkerHandler(workDir string) *WorkerHandler {
	return &WorkerHandler{
		state:   "idle",
		workDir: workDir,
	}
}

// ChatRequest is the JSON payload for POST /chat.
type ChatRequest struct {
	TaskID      string           `json:"task_id"`
	SessionID   string           `json:"session_id"`
	Message     string           `json:"message"`
	History     []HistoryMessage `json:"history,omitempty"`
	Config      ChatConfig       `json:"config"`
	CallbackURL string           `json:"callback_url"` // e.g. "http://backend:8080/internal"
}

// HistoryMessage represents a single message in conversation history.
type HistoryMessage struct {
	Role    string `json:"role"` // "human", "assistant", "system"
	Content string `json:"content"`
}

// ChatConfig holds the LLM and execution configuration.
type ChatConfig struct {
	Provider     string   `json:"provider"` // "anthropic", "openai"
	Model        string   `json:"model"`    // "claude-sonnet-4-20250514"
	APIKey       string   `json:"api_key"`
	SystemPrompt string   `json:"system_prompt"`
	MaxSteps     int      `json:"max_steps"`
	MaxTokens    int      `json:"max_tokens"`
	ToolNames    []string `json:"tool_names,omitempty"` // override default tools
}

// RegisterRoutes sets up the HTTP handler routes.
func (h *WorkerHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /chat", h.handleChat)
	mux.HandleFunc("GET /status", h.handleStatus)
	mux.HandleFunc("POST /stop", h.handleStop)
	mux.HandleFunc("GET /health", h.handleHealth)
}

// handleChat starts the ReAct loop in the background.
func (h *WorkerHandler) handleChat(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	busy := h.state == "processing"
	h.mu.RUnlock()

	if busy {
		writeJSON(w, http.StatusConflict, map[string]string{
			"error": "agent is already processing a task",
		})
		return
	}

	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	if req.Message == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}
	if req.Config.APIKey == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "config.api_key is required"})
		return
	}

	// Create LLM model
	llmModel, err := createModel(req.Config)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to create LLM: " + err.Error()})
		return
	}

	// Set up tools
	toolNames := req.Config.ToolNames
	if len(toolNames) == 0 {
		toolNames = []string{"shell", "read_file", "write_file", "list_files", "search", "git", "python_exec"}
	}
	tools := CreateLocalTools(h.workDir, toolNames)

	// Set up callback with sandbox ID and authentication token
	var callback *CallbackClient
	if req.CallbackURL != "" {
		sandboxID := os.Getenv("SANDBOX_ID")
		callbackToken := os.Getenv("CALLBACK_TOKEN")
		callback = NewCallbackClient(req.CallbackURL, sandboxID, callbackToken)
	}

	// Convert history
	history := convertHistory(req.History)

	// Create executor
	// 공통 프롬프트(Go embed) + 에이전트별 프롬프트(req.Config.SystemPrompt)를 조합합니다.
	executor := NewWorkerExecutor(WorkerExecutorOpts{
		LLM:         llmModel,
		Tools:       tools,
		MaxSteps:    req.Config.MaxSteps,
		MaxTokens:   req.Config.MaxTokens,
		Callback:    callback,
		TaskID:      req.TaskID,
		SessionID:   req.SessionID,
		History:     history,
		WorkDir:     h.workDir,
		AgentPrompt: req.Config.SystemPrompt, // 에이전트별 프롬프트 (prompt.md 내용)
	})

	// Start background execution
	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	h.state = "processing"
	h.cancel = cancel
	h.mu.Unlock()

	go func() {
		defer func() {
			h.mu.Lock()
			h.state = "idle"
			h.cancel = nil
			h.mu.Unlock()
			cancel()
		}()

		log.Printf("[Worker] Starting ReAct loop for task %s", req.TaskID)
		result, err := executor.Run(ctx, req.Message)

		// Report completion to Backend
		if callback != nil {
			report := CompleteReport{
				TaskID:    req.TaskID,
				SessionID: req.SessionID,
				Status:    "completed",
			}
			if result != nil {
				report.Status = result.Status
				report.Response = result.Output
				report.TotalSteps = result.Steps
			}
			if err != nil {
				report.Status = "failed"
				report.Error = err.Error()
			}
			if cbErr := callback.ReportComplete(report); cbErr != nil {
				log.Printf("[Worker] Failed to report completion: %v", cbErr)
			}
		}

		if err != nil {
			log.Printf("[Worker] Task %s failed: %v", req.TaskID, err)
		} else {
			log.Printf("[Worker] Task %s completed: status=%s, steps=%d", req.TaskID, result.Status, result.Steps)
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":  "accepted",
		"task_id": req.TaskID,
	})
}

// handleStatus returns the current worker state.
func (h *WorkerHandler) handleStatus(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	state := h.state
	h.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]string{
		"status": state,
	})
}

// handleStop cancels the current execution.
func (h *WorkerHandler) handleStop(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	if h.cancel != nil {
		h.cancel()
	}
	h.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "stop_requested",
	})
}

// handleHealth is the readiness/liveness probe endpoint.
func (h *WorkerHandler) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"time":   time.Now().Format(time.RFC3339),
	})
}

// --- Helpers ---

func createModel(cfg ChatConfig) (llms.Model, error) {
	switch cfg.Provider {
	case "anthropic":
		return anthropic.New(
			anthropic.WithToken(cfg.APIKey),
			anthropic.WithModel(cfg.Model),
		)
	case "openai":
		return openai.New(
			openai.WithToken(cfg.APIKey),
			openai.WithModel(cfg.Model),
		)
	default:
		return nil, fmt.Errorf("unsupported provider: %s", cfg.Provider)
	}
}

func convertHistory(msgs []HistoryMessage) []llms.MessageContent {
	var result []llms.MessageContent
	for _, m := range msgs {
		var role llms.ChatMessageType
		switch m.Role {
		case "human", "user":
			role = llms.ChatMessageTypeHuman
		case "assistant", "ai":
			role = llms.ChatMessageTypeAI
		case "system":
			role = llms.ChatMessageTypeSystem
		default:
			role = llms.ChatMessageTypeHuman
		}
		result = append(result, llms.TextParts(role, m.Content))
	}
	return result
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
