package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

// AgentClient communicates with the agent-worker sidecar running inside a sandbox pod.
type AgentClient struct {
	httpClient *http.Client
	k8s        *K8sClient
}

// NewAgentClient creates a new client for talking to agent-worker sidecars.
func NewAgentClient(k8s *K8sClient) *AgentClient {
	return &AgentClient{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		k8s: k8s,
	}
}

// AgentChatRequest is sent to the agent-worker's POST /chat endpoint.
type AgentChatRequest struct {
	TaskID      string          `json:"task_id"`
	SessionID   string          `json:"session_id"`
	Message     string          `json:"message"`
	History     []HistoryMsg    `json:"history,omitempty"`
	Config      AgentChatConfig `json:"config"`
	CallbackURL string          `json:"callback_url"`
}

// HistoryMsg is a simplified message for history.
type HistoryMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// AgentChatConfig holds LLM and tool configuration.
type AgentChatConfig struct {
	Provider     string   `json:"provider"`
	Model        string   `json:"model"`
	APIKey       string   `json:"api_key"`
	SystemPrompt string   `json:"system_prompt"`
	MaxSteps     int      `json:"max_steps"`
	MaxTokens    int      `json:"max_tokens"`
	ToolNames    []string `json:"tool_names,omitempty"`
}

// AgentStatusResponse is the response from agent-worker's GET /status.
type AgentStatusResponse struct {
	Status string `json:"status"` // "idle" or "processing"
}

// SendChat sends a chat message to the agent-worker in the given sandbox.
// It resolves the pod IP, then POSTs to http://{pod-ip}:9090/chat.
func (c *AgentClient) SendChat(ctx context.Context, sandboxID string, req AgentChatRequest) error {
	url, err := c.workerURL(ctx, sandboxID, "/chat")
	if err != nil {
		return err
	}

	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("failed to marshal chat request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to create HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("failed to send chat to agent-worker: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusOK {
		return nil
	}

	respBody, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("agent-worker returned status %d: %s", resp.StatusCode, string(respBody))
}

// GetStatus checks the agent-worker's current execution state.
func (c *AgentClient) GetStatus(ctx context.Context, sandboxID string) (*AgentStatusResponse, error) {
	url, err := c.workerURL(ctx, sandboxID, "/status")
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to get agent-worker status: %w", err)
	}
	defer resp.Body.Close()

	var status AgentStatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		return nil, fmt.Errorf("failed to decode status response: %w", err)
	}
	return &status, nil
}

// Stop requests the agent-worker to cancel the current execution.
func (c *AgentClient) Stop(ctx context.Context, sandboxID string) error {
	url, err := c.workerURL(ctx, sandboxID, "/stop")
	if err != nil {
		return err
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, nil)
	if err != nil {
		return err
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("failed to stop agent-worker: %w", err)
	}
	defer resp.Body.Close()
	return nil
}

// WaitForReady waits until the agent-worker's /health endpoint responds.
func (c *AgentClient) WaitForReady(ctx context.Context, sandboxID string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		url, err := c.workerURL(ctx, sandboxID, "/health")
		if err != nil {
			log.Printf("[AgentClient] Waiting for pod IP... (%v)", err)
			time.Sleep(2 * time.Second)
			continue
		}

		httpReq, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
		resp, err := c.httpClient.Do(httpReq)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				log.Printf("[AgentClient] agent-worker ready at %s", url)
				return nil
			}
		}

		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("agent-worker not ready after %v", timeout)
}

// workerURL resolves the pod IP and constructs the agent-worker URL.
func (c *AgentClient) workerURL(ctx context.Context, sandboxID, path string) (string, error) {
	ip, err := c.k8s.GetPodIP(ctx, sandboxID)
	if err != nil {
		return "", fmt.Errorf("failed to get pod IP for sandbox %s: %w", sandboxID, err)
	}
	return fmt.Sprintf("http://%s:9090%s", ip, path), nil
}
