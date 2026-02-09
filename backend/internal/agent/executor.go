package agent

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/tools"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
)

// ExecutionResult represents the result of autonomous agent execution
type ExecutionResult struct {
	Status string `json:"status"` // completed, max_steps_reached, failed, interrupted
	Output string `json:"output"`
	Steps  int    `json:"steps"`
	Error  string `json:"error,omitempty"`
}

// AgentExecutor runs an autonomous ReAct loop in a sandbox
type AgentExecutor struct {
	llm          llms.Model
	tools        []tools.Tool
	toolMap      map[string]tools.Tool
	maxSteps     int
	maxDuration  time.Duration
	stepRepo     *repository.StepRepository
	taskID       string
	sessionID    *string
	systemPrompt string
}

// AgentExecutorOpts contains options for creating an AgentExecutor
type AgentExecutorOpts struct {
	LLM          llms.Model
	Tools        []tools.Tool
	MaxSteps     int
	MaxDuration  time.Duration
	StepRepo     *repository.StepRepository
	TaskID       string
	SessionID    *string
	SystemPrompt string
}

// NewAgentExecutor creates a new executor
func NewAgentExecutor(opts AgentExecutorOpts) *AgentExecutor {
	if opts.MaxSteps <= 0 {
		opts.MaxSteps = 50
	}
	if opts.MaxDuration <= 0 {
		opts.MaxDuration = 30 * time.Minute
	}

	toolMap := make(map[string]tools.Tool)
	for _, t := range opts.Tools {
		toolMap[t.Name()] = t
	}

	return &AgentExecutor{
		llm:          opts.LLM,
		tools:        opts.Tools,
		toolMap:      toolMap,
		maxSteps:     opts.MaxSteps,
		maxDuration:  opts.MaxDuration,
		stepRepo:     opts.StepRepo,
		taskID:       opts.TaskID,
		sessionID:    opts.SessionID,
		systemPrompt: opts.SystemPrompt,
	}
}

// Run executes the ReAct loop until completion or max steps
func (e *AgentExecutor) Run(ctx context.Context, task string) (*ExecutionResult, error) {
	ctx, cancel := context.WithTimeout(ctx, e.maxDuration)
	defer cancel()

	// Build initial messages
	messages := []llms.MessageContent{
		llms.TextParts(llms.ChatMessageTypeSystem, e.systemPrompt),
		llms.TextParts(llms.ChatMessageTypeHuman, task),
	}

	// Build tool definitions for LLM with proper parameter schemas
	toolDefs := make([]llms.Tool, 0, len(e.tools))
	for _, t := range e.tools {
		toolDefs = append(toolDefs, llms.Tool{
			Type: "function",
			Function: &llms.FunctionDefinition{
				Name:        t.Name(),
				Description: t.Description(),
				Parameters:  toolParameterSchema(t.Name()),
			},
		})
	}

	stepNum := 0

	for step := 0; step < e.maxSteps; step++ {
		// Check context cancellation
		select {
		case <-ctx.Done():
			// Use Background context since ctx is cancelled - DB write needs a live context
			e.saveStep(context.Background(), stepNum, "interrupted", nil, nil, nil, strPtr("execution cancelled"))
			return &ExecutionResult{Status: "interrupted", Steps: step}, ctx.Err()
		default:
		}

		// 1. Call LLM with tools
		resp, err := e.llm.GenerateContent(ctx, messages, llms.WithTools(toolDefs))
		if err != nil {
			errMsg := err.Error()
			e.saveStep(ctx, stepNum, "error", nil, nil, nil, &errMsg)
			stepNum++
			return &ExecutionResult{Status: "failed", Error: errMsg, Steps: step + 1}, err
		}

		if len(resp.Choices) == 0 {
			return &ExecutionResult{Status: "failed", Error: "empty LLM response", Steps: step + 1}, fmt.Errorf("empty response")
		}

		choice := resp.Choices[0]

		// 2. Check for tool calls
		if len(choice.ToolCalls) > 0 {
			// Add assistant message with tool calls to context (required by langchaingo)
			assistantParts := make([]llms.ContentPart, 0, len(choice.ToolCalls))
			for _, tc := range choice.ToolCalls {
				assistantParts = append(assistantParts, tc)
			}
			messages = append(messages, llms.MessageContent{
				Role:  llms.ChatMessageTypeAI,
				Parts: assistantParts,
			})

			// Execute each tool call
			for _, tc := range choice.ToolCalls {
				toolName := tc.FunctionCall.Name
				toolInput := tc.FunctionCall.Arguments

				e.saveStep(ctx, stepNum, "action", &toolName, &toolInput, nil, nil)
				stepNum++

				// Execute tool with retry (3 attempts, exponential backoff)
				start := time.Now()
				tool, exists := e.toolMap[toolName]
				var result string
				if !exists {
					result = fmt.Sprintf("Error: tool '%s' not found. Available tools: %s", toolName, e.availableToolNames())
				} else {
					maxRetries := 3
					for attempt := 0; attempt < maxRetries; attempt++ {
						var execErr error
						result, execErr = tool.Call(ctx, toolInput)
						if execErr == nil {
							break
						}
						if attempt < maxRetries-1 {
							time.Sleep(time.Duration(1<<attempt) * time.Second) // 1s, 2s, 4s
							log.Printf("Tool %s retry %d/%d: %v", toolName, attempt+1, maxRetries, execErr)
						} else {
							// All retries failed - return error as string for LLM self-correction
							result = fmt.Sprintf("Error after %d retries: %v. Try a different approach.", maxRetries, execErr)
						}
					}
				}
				durationMs := int(time.Since(start).Milliseconds())

				e.saveStepWithDuration(ctx, stepNum, "observation", &toolName, nil, &result, nil, &durationMs)
				stepNum++

				// Add tool result to messages
				messages = append(messages, llms.MessageContent{
					Role: llms.ChatMessageTypeTool,
					Parts: []llms.ContentPart{
						llms.ToolCallResponse{
							ToolCallID: tc.ID,
							Name:       toolName,
							Content:    result,
						},
					},
				})
			}
			continue
		}

		// 3. No tool calls = final response (completion)
		output := choice.Content
		e.saveStep(ctx, stepNum, "finish", nil, nil, nil, &output)

		return &ExecutionResult{
			Status: "completed",
			Output: output,
			Steps:  step + 1,
		}, nil
	}

	return &ExecutionResult{Status: "max_steps_reached", Steps: e.maxSteps}, nil
}

func (e *AgentExecutor) saveStepWithDuration(ctx context.Context, stepNum int, stepType string, toolName, toolInput, toolOutput, content *string, durationMs *int) {
	if e.stepRepo == nil {
		return
	}
	step := &model.ExecutionStep{
		TaskID:     e.taskID,
		SessionID:  e.sessionID,
		StepNumber: stepNum,
		StepType:   stepType,
		ToolName:   toolName,
		ToolInput:  toolInput,
		ToolOutput: toolOutput,
		Content:    content,
		DurationMs: durationMs,
	}
	if err := e.stepRepo.Save(ctx, step); err != nil {
		log.Printf("Warning: failed to save execution step: %v", err)
	}
}

func (e *AgentExecutor) saveStep(ctx context.Context, stepNum int, stepType string, toolName, toolInput, toolOutput, content *string) {
	if e.stepRepo == nil {
		return
	}
	step := &model.ExecutionStep{
		TaskID:     e.taskID,
		SessionID:  e.sessionID,
		StepNumber: stepNum,
		StepType:   stepType,
		ToolName:   toolName,
		ToolInput:  toolInput,
		ToolOutput: toolOutput,
		Content:    content,
	}
	if err := e.stepRepo.Save(ctx, step); err != nil {
		log.Printf("Warning: failed to save execution step: %v", err)
	}
}

// toolParameterSchema returns the JSON Schema for a tool's parameters
func toolParameterSchema(name string) map[string]interface{} {
	schemas := map[string]map[string]interface{}{
		"shell": {
			"type": "object",
			"properties": map[string]interface{}{
				"command": map[string]interface{}{"type": "string", "description": "Shell command to execute"},
			},
			"required": []string{"command"},
		},
		"read_file": {
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{"type": "string", "description": "File path to read"},
			},
			"required": []string{"path"},
		},
		"write_file": {
			"type": "object",
			"properties": map[string]interface{}{
				"path":    map[string]interface{}{"type": "string", "description": "File path to write"},
				"content": map[string]interface{}{"type": "string", "description": "Content to write"},
			},
			"required": []string{"path", "content"},
		},
		"list_files": {
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{"type": "string", "description": "Directory path to list"},
			},
		},
		"search": {
			"type": "object",
			"properties": map[string]interface{}{
				"pattern": map[string]interface{}{"type": "string", "description": "Text pattern to search"},
				"path":    map[string]interface{}{"type": "string", "description": "Directory to search in"},
			},
			"required": []string{"pattern"},
		},
		"git": {
			"type": "object",
			"properties": map[string]interface{}{
				"command": map[string]interface{}{"type": "string", "description": "Git command (e.g. status, add ., commit -m msg)"},
			},
			"required": []string{"command"},
		},
		"web_browse": {
			"type": "object",
			"properties": map[string]interface{}{
				"url": map[string]interface{}{"type": "string", "description": "URL to fetch"},
			},
			"required": []string{"url"},
		},
		"python_exec": {
			"type": "object",
			"properties": map[string]interface{}{
				"code": map[string]interface{}{"type": "string", "description": "Python code to execute"},
			},
			"required": []string{"code"},
		},
	}
	if schema, ok := schemas[name]; ok {
		return schema
	}
	return map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
}

func (e *AgentExecutor) availableToolNames() string {
	names := make([]string, 0, len(e.tools))
	for _, t := range e.tools {
		names = append(names, t.Name())
	}
	return fmt.Sprintf("[%s]", strings.Join(names, ", "))
}

func strPtr(s string) *string { return &s }
