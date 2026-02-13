package worker

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tmc/langchaingo/llms"
)

// ExecutionResult represents the result of an autonomous agent execution.
type ExecutionResult struct {
	Status string `json:"status"` // completed, max_steps_reached, failed, interrupted
	Output string `json:"output"`
	Steps  int    `json:"steps"`
	Error  string `json:"error,omitempty"`
}

// WorkerExecutor runs the ReAct loop locally inside the sandbox pod.
// Unlike the old AgentExecutor, this does NOT access DB directly.
// Instead, it reports steps via the CallbackClient.
type WorkerExecutor struct {
	llm          llms.Model
	tools        []LocalToolInterface
	toolMap      map[string]LocalToolInterface
	maxSteps     int
	maxTokens    int
	maxDuration  time.Duration
	callback     *CallbackClient
	taskID       string
	sessionID    string
	systemPrompt string
	history      []llms.MessageContent
	workDir      string // 작업 디렉토리 (todo.md 읽기 등에 사용)
}

// WorkerExecutorOpts holds the configuration for creating a WorkerExecutor.
type WorkerExecutorOpts struct {
	LLM         llms.Model
	Tools       []LocalToolInterface
	MaxSteps    int
	MaxTokens   int
	MaxDuration time.Duration
	Callback    *CallbackClient
	TaskID      string
	SessionID   string
	History     []llms.MessageContent
	WorkDir     string
	AgentPrompt string // 에이전트별 고유 프롬프트 (prompt.md에서 로드)
}

// NewWorkerExecutor creates a new executor for the agent worker.
func NewWorkerExecutor(opts WorkerExecutorOpts) *WorkerExecutor {
	if opts.MaxSteps <= 0 {
		opts.MaxSteps = 30
	}
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = 8192
	}
	if opts.MaxDuration <= 0 {
		opts.MaxDuration = 30 * time.Minute
	}

	toolMap := make(map[string]LocalToolInterface)
	for _, t := range opts.Tools {
		toolMap[t.Name()] = t
	}

	// 시스템 프롬프트를 모듈식으로 빌드합니다.
	// 공통 모듈 (prompts/*.md) + 에이전트별 프롬프트 (prompt.md)를 조합합니다.
	systemPrompt := BuildSystemPrompt(opts.AgentPrompt)

	workDir := opts.WorkDir
	if workDir == "" {
		workDir = "/workspace"
	}

	return &WorkerExecutor{
		llm:          opts.LLM,
		tools:        opts.Tools,
		toolMap:      toolMap,
		maxSteps:     opts.MaxSteps,
		maxTokens:    opts.MaxTokens,
		maxDuration:  opts.MaxDuration,
		callback:     opts.Callback,
		taskID:       opts.TaskID,
		sessionID:    opts.SessionID,
		systemPrompt: systemPrompt,
		history:      opts.History,
		workDir:      workDir,
	}
}

// Run executes the ReAct loop until completion or max steps.
func (e *WorkerExecutor) Run(ctx context.Context, task string) (*ExecutionResult, error) {
	ctx, cancel := context.WithTimeout(ctx, e.maxDuration)
	defer cancel()

	// Build initial messages: system prompt + history + current task
	messages := []llms.MessageContent{
		llms.TextParts(llms.ChatMessageTypeSystem, e.systemPrompt),
	}
	if len(e.history) > 0 {
		messages = append(messages, e.history...)
		log.Printf("[WorkerExecutor] Loaded %d history messages", len(e.history))
	}
	messages = append(messages, llms.TextParts(llms.ChatMessageTypeHuman, task))

	// Build tool definitions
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
	log.Printf("[WorkerExecutor] Task %s: %d tools, system_prompt len=%d", e.taskID, len(toolDefs), len(e.systemPrompt))

	stepNum := 0

	for step := 0; step < e.maxSteps; step++ {
		select {
		case <-ctx.Done():
			e.reportStep(stepNum, "interrupted", nil, nil, nil, strPtr("execution cancelled"), nil)
			return &ExecutionResult{Status: "interrupted", Steps: step}, ctx.Err()
		default:
		}

		// 컨텍스트 압축: 매 5스텝마다 오래된 도구 결과를 compact로 변환합니다.
		// Manus의 "Reduce Context" 전략:
		//   - 최근 N개 메시지는 full (전체 내용 유지)
		//   - 오래된 메시지는 compact (요약으로 대체)
		// 이렇게 하면 토큰을 절약하면서도 정보를 완전히 잃지 않습니다.
		if step > 0 && step%5 == 0 {
			messages = compactOldMessages(messages, 6) // 최근 6개 메시지(3쌍)는 유지
			log.Printf("[WorkerExecutor] Compacted context at step %d, messages=%d", step, len(messages))
		}

		// 1. Call LLM (let the model decide whether to use tools or respond directly)
		callOpts := []llms.CallOption{
			llms.WithTools(toolDefs),
			llms.WithMaxTokens(e.maxTokens),
		}

		resp, err := e.llm.GenerateContent(ctx, messages, callOpts...)
		if err != nil {
			errMsg := err.Error()
			e.reportStep(stepNum, "error", nil, nil, nil, &errMsg, nil)
			return &ExecutionResult{Status: "failed", Error: errMsg, Steps: step + 1}, err
		}

		if len(resp.Choices) == 0 {
			return &ExecutionResult{Status: "failed", Error: "empty LLM response", Steps: step + 1}, fmt.Errorf("empty response")
		}

		// Merge tool calls and text from all choices
		var allToolCalls []llms.ToolCall
		var textContent string
		var stopReason string
		for _, ch := range resp.Choices {
			if ch.StopReason != "" {
				stopReason = ch.StopReason
			}
			if len(ch.ToolCalls) > 0 {
				allToolCalls = append(allToolCalls, ch.ToolCalls...)
			}
			if ch.Content != "" {
				textContent = ch.Content
			}
		}
		log.Printf("[WorkerExecutor] Step %d: tool_calls=%d, text_len=%d, stop=%s",
			step, len(allToolCalls), len(textContent), stopReason)

		// 2. Handle tool calls
		if len(allToolCalls) > 0 {
			if textContent != "" {
				// Report the agent's thinking/planning as a visible step
				e.reportStep(stepNum, "thinking", nil, nil, nil, &textContent, nil)
				stepNum++

				messages = append(messages, llms.MessageContent{
					Role:  llms.ChatMessageTypeAI,
					Parts: []llms.ContentPart{llms.TextContent{Text: textContent}},
				})
			}
			for _, tc := range allToolCalls {
				messages = append(messages, llms.MessageContent{
					Role:  llms.ChatMessageTypeAI,
					Parts: []llms.ContentPart{tc},
				})
			}

			for _, tc := range allToolCalls {
				toolName := tc.FunctionCall.Name
				toolInput := tc.FunctionCall.Arguments
				log.Printf("[WorkerExecutor] Tool: %s, input: %s", toolName, truncate(toolInput, 200))

				e.reportStep(stepNum, "action", &toolName, &toolInput, nil, nil, nil)
				stepNum++

				// Execute tool locally
				start := time.Now()
				tool, exists := e.toolMap[toolName]
				var result string
				if !exists {
					result = fmt.Sprintf("Error: tool '%s' not found. Available tools: %s", toolName, e.availableToolNames())
				} else {
					// 에러 보존 전략 (Manus의 "Keep the Wrong Stuff In"):
					// 재시도하지 않고 에러를 그대로 컨텍스트에 남깁니다.
					// LLM이 에러 메시지를 보고 스스로 다른 접근법을 선택하도록 합니다.
					// 이렇게 하면:
					//   1. 같은 실수를 반복하지 않음 (에러가 컨텍스트에 남아있으므로)
					//   2. LLM이 에러에서 학습함 (in-context learning)
					//   3. 불필요한 재시도 시간 절약
					var execErr error
					result, execErr = tool.Call(ctx, toolInput)
					if execErr != nil {
						// 에러를 명확한 형식으로 포맷팅하여 LLM이 이해하기 쉽게 만듦
						result = fmt.Sprintf("Error: %v\nPlease analyze this error and try a different approach.", execErr)
						log.Printf("[WorkerExecutor] Tool %s error (kept in context): %v", toolName, execErr)
					}
				}
				durationMs := int(time.Since(start).Milliseconds())
				log.Printf("[WorkerExecutor] Tool %s result (len=%d, %dms): %s",
					toolName, len(result), durationMs, truncate(result, 200))

				// 프론트엔드에는 원본 결과를 보냅니다 (사용자가 전체 내용 확인 가능)
				e.reportStep(stepNum, "observation", &toolName, nil, &result, nil, &durationMs)
				stepNum++

				// 파일 시스템 메모리: 결과가 크면 파일에 저장하고 LLM에는 경로만 전달
				// Manus의 "Use the File System as External Memory" 전략
				// 단, read_file은 에이전트가 명시적으로 파일 내용을 요청한 것이므로 잘라서는 안 됨
				contextResult := result
				if len(result) > 2000 && !strings.HasPrefix(result, "Error") && toolName != "read_file" {
					contextResult = e.spillToFile(toolName, step, result)
				}

				messages = append(messages, llms.MessageContent{
					Role: llms.ChatMessageTypeTool,
					Parts: []llms.ContentPart{
						llms.ToolCallResponse{
							ToolCallID: tc.ID,
							Name:       toolName,
							Content:    contextResult, // 축약된 결과 또는 원본
						},
					},
				})
			}

			// todo.md 리마인더: 매 3스텝마다 todo.md를 읽어서 컨텍스트에 주입합니다.
			// Manus의 핵심 기법 - "Manipulate Attention Through Recitation"
			// LLM은 컨텍스트 중간을 잊기 쉬우므로, 계획을 컨텍스트 끝에 반복해서 넣으면
			// 모델의 attention이 목표에 계속 집중됩니다.
			if (step+1)%3 == 0 {
				if reminder := e.readTodoReminder(); reminder != "" {
					messages = append(messages, llms.MessageContent{
						Role:  llms.ChatMessageTypeHuman,
						Parts: []llms.ContentPart{llms.TextContent{Text: reminder}},
					})
					log.Printf("[WorkerExecutor] Injected todo.md reminder at step %d", step)
				}
			}

			continue
		}

		// 3. No tool calls = final response
		e.reportStep(stepNum, "finish", nil, nil, nil, &textContent, nil)
		return &ExecutionResult{
			Status: "completed",
			Output: textContent,
			Steps:  step + 1,
		}, nil
	}

	// max_steps 도달: 진행 상황 요약 메시지를 생성하고 사용자에게 계속 여부를 물어봅니다.
	summary := e.buildMaxStepsSummary()
	e.reportStep(stepNum, "finish", nil, nil, nil, &summary, nil)
	return &ExecutionResult{
		Status: "max_steps_reached",
		Output: summary,
		Steps:  e.maxSteps,
	}, nil
}

// buildMaxStepsSummary는 max_steps에 도달했을 때 진행 상황 요약 메시지를 생성합니다.
// todo.md가 있으면 현재 진행 상황을 포함하고, 사용자에게 계속 여부를 물어봅니다.
func (e *WorkerExecutor) buildMaxStepsSummary() string {
	var sb strings.Builder
	sb.WriteString("⚠️ **최대 실행 단계에 도달했습니다.**\n\n")

	// todo.md가 있으면 현재 진행 상황 포함
	todoPath := filepath.Join(e.workDir, "todo.md")
	if data, err := os.ReadFile(todoPath); err == nil && len(data) > 0 {
		sb.WriteString("### 현재 작업 진행 상황\n")
		sb.WriteString("```\n")
		sb.WriteString(strings.TrimSpace(string(data)))
		sb.WriteString("\n```\n\n")
	}

	sb.WriteString("남은 작업을 계속 진행할까요?")
	return sb.String()
}

// reportStep sends a step report to the Backend via callback.
func (e *WorkerExecutor) reportStep(stepNum int, stepType string, toolName, toolInput, toolOutput, content *string, durationMs *int) {
	if e.callback == nil {
		return
	}
	step := StepReport{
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
	if err := e.callback.ReportStep(step); err != nil {
		log.Printf("[WorkerExecutor] Warning: failed to report step: %v", err)
	}
}

// toolParameterSchema returns the JSON Schema for a tool's parameters.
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

func (e *WorkerExecutor) availableToolNames() string {
	names := make([]string, 0, len(e.tools))
	for _, t := range e.tools {
		names = append(names, t.Name())
	}
	return fmt.Sprintf("[%s]", strings.Join(names, ", "))
}

func strPtr(s string) *string { return &s }

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// compactOldMessages는 오래된 메시지의 도구 결과를 요약하여 컨텍스트 크기를 줄입니다.
// keepRecentN: 이 개수의 최근 메시지는 원본 유지 (나머지가 압축 대상)
//
// 압축 대상:
//   - Tool 결과 (ToolCallResponse): 긴 출력을 한 줄 요약으로 변환
//   - AI 메시지 중 ToolCall: 도구 이름만 유지, 전체 인자 제거
//
// 압축하지 않는 것:
//   - System 메시지 (항상 전체 유지)
//   - Human 메시지 (사용자 입력은 보존)
//   - 최근 keepRecentN개 메시지
func compactOldMessages(messages []llms.MessageContent, keepRecentN int) []llms.MessageContent {
	if len(messages) <= keepRecentN {
		return messages // 메시지가 적으면 압축 불필요
	}

	cutoff := len(messages) - keepRecentN
	result := make([]llms.MessageContent, 0, len(messages))

	for i, msg := range messages {
		if i >= cutoff {
			// 최근 메시지: 그대로 유지
			result = append(result, msg)
			continue
		}

		switch msg.Role {
		case llms.ChatMessageTypeSystem, llms.ChatMessageTypeHuman:
			// 시스템/사용자 메시지: 항상 보존
			result = append(result, msg)

		case llms.ChatMessageTypeTool:
			// 도구 결과: 요약으로 대체
			compacted := compactToolMessage(msg)
			result = append(result, compacted)

		case llms.ChatMessageTypeAI:
			// AI 메시지: ToolCall이 있으면 인자를 축약
			compacted := compactAIMessage(msg)
			result = append(result, compacted)

		default:
			result = append(result, msg)
		}
	}

	return result
}

// compactToolMessage는 도구 응답 메시지의 content를 요약합니다.
func compactToolMessage(msg llms.MessageContent) llms.MessageContent {
	newParts := make([]llms.ContentPart, 0, len(msg.Parts))
	for _, part := range msg.Parts {
		if tcr, ok := part.(llms.ToolCallResponse); ok {
			// 결과가 200자 이하면 그대로 유지
			if len(tcr.Content) <= 200 {
				newParts = append(newParts, tcr)
				continue
			}
			// 긴 결과는 한 줄 요약으로 변환
			summary := fmt.Sprintf("[Compacted: %s result, %d chars]", tcr.Name, len(tcr.Content))
			if strings.HasPrefix(tcr.Content, "Error") {
				// 에러는 보존 (Manus의 "Keep the Wrong Stuff In")
				summary = tcr.Content
			}
			newParts = append(newParts, llms.ToolCallResponse{
				ToolCallID: tcr.ToolCallID,
				Name:       tcr.Name,
				Content:    summary,
			})
		} else {
			newParts = append(newParts, part)
		}
	}
	return llms.MessageContent{Role: msg.Role, Parts: newParts}
}

// compactAIMessage는 AI 메시지에서 ToolCall의 인자를 축약합니다.
func compactAIMessage(msg llms.MessageContent) llms.MessageContent {
	newParts := make([]llms.ContentPart, 0, len(msg.Parts))
	for _, part := range msg.Parts {
		if tc, ok := part.(llms.ToolCall); ok {
			// 도구 인자가 200자 이하면 그대로 유지
			if len(tc.FunctionCall.Arguments) <= 200 {
				newParts = append(newParts, tc)
				continue
			}
			// 긴 인자(예: write_file의 content)는 축약
			newParts = append(newParts, llms.ToolCall{
				ID:   tc.ID,
				Type: tc.Type,
				FunctionCall: &llms.FunctionCall{
					Name:      tc.FunctionCall.Name,
					Arguments: fmt.Sprintf("{\"_compacted\": \"args %d chars\"}", len(tc.FunctionCall.Arguments)),
				},
			})
		} else {
			newParts = append(newParts, part)
		}
	}
	return llms.MessageContent{Role: msg.Role, Parts: newParts}
}

// readTodoReminder reads /workspace/todo.md and formats it as a context reminder.
// 에이전트가 만든 todo.md를 읽어서 "현재 진행 상태"를 컨텍스트에 주입합니다.
// 파일이 없으면 빈 문자열을 반환합니다 (에이전트가 아직 todo.md를 안 만든 경우).
func (e *WorkerExecutor) readTodoReminder() string {
	todoPath := filepath.Join(e.workDir, "todo.md")
	data, err := os.ReadFile(todoPath)
	if err != nil {
		// todo.md가 없으면 만들라고 알림
		return "[PLAN_STATUS] WARNING: /workspace/todo.md does not exist. You MUST create it now with a checklist of remaining steps."
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return "[PLAN_STATUS] WARNING: /workspace/todo.md is empty. Update it with your current task plan."
	}
	return fmt.Sprintf("[PLAN_STATUS] Current todo.md:\n%s\n\nUpdate todo.md to reflect progress, then continue with the next uncompleted step.", content)
}

// spillToFile은 큰 도구 결과를 파일에 저장하고 경로+요약을 반환합니다.
// 이렇게 하면:
//   - LLM 컨텍스트에 2000자짜리 결과 대신 ~100자 요약만 들어감
//   - LLM이 전체 내용이 필요하면 read_file 도구로 읽을 수 있음
//   - 파일 시스템이 "외부 메모리" 역할을 함
func (e *WorkerExecutor) spillToFile(toolName string, step int, result string) string {
	// .agent_output/ 디렉토리에 저장
	outDir := filepath.Join(e.workDir, ".agent_output")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		log.Printf("[WorkerExecutor] Failed to create .agent_output dir: %v", err)
		return result // 실패하면 원본 반환
	}

	filename := fmt.Sprintf("step_%d_%s.txt", step, toolName)
	outPath := filepath.Join(outDir, filename)

	if err := os.WriteFile(outPath, []byte(result), 0644); err != nil {
		log.Printf("[WorkerExecutor] Failed to write spill file: %v", err)
		return result
	}

	// LLM에 전달할 요약: 첫 500자 + 파일 경로
	preview := result
	if len(preview) > 500 {
		preview = preview[:500]
	}

	log.Printf("[WorkerExecutor] Spilled %d chars to %s", len(result), outPath)

	return fmt.Sprintf("%s\n\n[Output truncated. Full result (%d chars) saved to %s. Use read_file to view if needed.]",
		preview, len(result), outPath)
}
