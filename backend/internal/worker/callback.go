package worker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

// CallbackClient sends execution steps and completion events to the Backend API.
type CallbackClient struct {
	baseURL       string // e.g. "http://agent-sandbox-api.agent-sandbox.svc:8080/internal"
	sandboxID     string
	callbackToken string // Bearer token for authenticating callbacks
	httpClient    *http.Client
}

// NewCallbackClient creates a new callback client.
func NewCallbackClient(baseURL, sandboxID, callbackToken string) *CallbackClient {
	return &CallbackClient{
		baseURL:       baseURL,
		sandboxID:     sandboxID,
		callbackToken: callbackToken,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// StepReport is the payload sent for each execution step.
type StepReport struct {
	TaskID     string  `json:"task_id"`
	SessionID  string  `json:"session_id"`
	StepNumber int     `json:"step_number"`
	StepType   string  `json:"step_type"` // thought, action, observation, finish, error
	ToolName   *string `json:"tool_name,omitempty"`
	ToolInput  *string `json:"tool_input,omitempty"`
	ToolOutput *string `json:"tool_output,omitempty"`
	Content    *string `json:"content,omitempty"`
	DurationMs *int    `json:"duration_ms,omitempty"`
}

// CompleteReport is the payload sent when the task finishes.
type CompleteReport struct {
	TaskID     string `json:"task_id"`
	SessionID  string `json:"session_id"`
	Status     string `json:"status"` // completed, failed, max_steps_reached, interrupted
	Response   string `json:"response"`
	TotalSteps int    `json:"total_steps"`
	Error      string `json:"error,omitempty"`
}

// ReportStep sends a single execution step to the Backend.
// Retries up to 3 times on failure.
func (c *CallbackClient) ReportStep(step StepReport) error {
	return c.postWithRetry("/steps", step)
}

// ReportComplete sends the task completion event to the Backend.
// Retries up to 3 times on failure.
func (c *CallbackClient) ReportComplete(report CompleteReport) error {
	return c.postWithRetry("/complete", report)
}

func (c *CallbackClient) postWithRetry(path string, payload interface{}) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal payload: %w", err)
	}

	url := c.baseURL + path
	maxRetries := 3

	for attempt := 0; attempt < maxRetries; attempt++ {
		req, err := http.NewRequest("POST", url, bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("failed to create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Sandbox-ID", c.sandboxID)
		if c.callbackToken != "" {
			req.Header.Set("Authorization", "Bearer "+c.callbackToken)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			log.Printf("[Callback] attempt %d/%d failed for %s: %v", attempt+1, maxRetries, path, err)
			if attempt < maxRetries-1 {
				time.Sleep(time.Duration(1<<attempt) * time.Second) // 1s, 2s
				continue
			}
			return fmt.Errorf("callback failed after %d retries: %w", maxRetries, err)
		}
		resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}

		log.Printf("[Callback] attempt %d/%d got status %d for %s", attempt+1, maxRetries, resp.StatusCode, path)
		if attempt < maxRetries-1 {
			time.Sleep(time.Duration(1<<attempt) * time.Second)
			continue
		}
		return fmt.Errorf("callback returned status %d after %d retries", resp.StatusCode, maxRetries)
	}
	return nil
}
