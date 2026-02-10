package worker

import (
	"embed"
	"log"
	"strings"
)

// embed 지시자: 빌드 시 prompts/ 디렉토리의 모든 .md 파일을 바이너리에 포함시킵니다.
// 이렇게 하면 런타임에 별도 파일이 필요 없고, 프롬프트가 코드와 함께 버전 관리됩니다.
//
//go:embed prompts/*.md
var promptFS embed.FS

// PromptModule represents a named section of the system prompt.
// Manus의 모듈식 프롬프트 구조를 참고했습니다:
//   - System: 에이전트 정체성
//   - StepPolicy: 행동 규칙 (Analyze → Plan → Act → Observe)
//   - ToolGuide: 도구 사용 가이드
//   - OutputFormat: 출력 형식 규칙
type PromptModule struct {
	Name    string // 모듈 이름 (디버깅용)
	Content string // 실제 프롬프트 텍스트
}

// AssembleSystemPrompt combines prompt modules into a single system prompt string.
func AssembleSystemPrompt(modules []PromptModule) string {
	var parts []string
	for _, m := range modules {
		if m.Content != "" {
			parts = append(parts, m.Content)
		}
	}
	return strings.Join(parts, "\n\n")
}

// BuildSystemPrompt combines common embedded prompts with an agent-specific prompt.
// 최종 프롬프트 = 공통 모듈(prompts/*.md) + 에이전트별 프롬프트(prompt.md)
//
// 조합 순서:
//  1. system.md       - 에이전트 정체성 (공통)
//  2. agent prompt.md - 에이전트별 역할/전문성 (고유)
//  3. step_policy.md  - 행동 규칙 (공통)
//  4. tool_guide.md   - 도구 사용법 (공통)
//  5. output_format.md - 출력 형식 (공통)
//
// 에이전트 프롬프트가 system과 step_policy 사이에 위치하여,
// "나는 누구인가" 바로 다음에 "내 전문 역할은 무엇인가"가 오게 됩니다.
func BuildSystemPrompt(agentPrompt string) string {
	system := loadModule("system", "prompts/system.md")
	stepPolicy := loadModule("step_policy", "prompts/step_policy.md")
	toolGuide := loadModule("tool_guide", "prompts/tool_guide.md")
	outputFormat := loadModule("output_format", "prompts/output_format.md")

	modules := []PromptModule{system}
	if agentPrompt != "" {
		modules = append(modules, PromptModule{Name: "agent_role", Content: agentPrompt})
	}
	modules = append(modules, stepPolicy, toolGuide, outputFormat)

	return AssembleSystemPrompt(modules)
}

// loadModule reads a single prompt file from the embedded filesystem.
func loadModule(name, path string) PromptModule {
	data, err := promptFS.ReadFile(path)
	if err != nil {
		log.Printf("[Prompts] Warning: failed to load %s: %v", path, err)
		return PromptModule{Name: name, Content: ""}
	}
	return PromptModule{
		Name:    name,
		Content: strings.TrimSpace(string(data)),
	}
}
