# Autonomous Agent Sandbox Platform - Architecture Design

## 1. Vision

사용자가 **에이전트에게 작업을 맡기면, 격리된 샌드박스에서 자율적으로 수행하고 결과를 제공**하는 플랫폼.

## 2. 플랫폼이 제공하는 3가지

### 2.1 범용 에이전트 (Platform Agent) - P0

플랫폼이 기본 제공하는 에이전트. 사용자가 작업을 지시하면 알아서 수행한다.

```
사용자: "React로 포트폴리오 웹사이트 만들어줘"

범용 에이전트 (샌드박스 안에서 자율 실행):
  1. 요구사항 명확화 (필요 시 사용자에게 질문)
  2. 프로젝트 구조 설계
  3. 코드 작성 (파일 생성)
  4. 의존성 설치 (npm install)
  5. 빌드 + 테스트
  6. Git repo 초기화 + commit
  7. 결과 보고 (스크린샷 + 코드 링크)

사용자: 진행 상황을 실시간으로 확인 가능
```

- **만드는 사람**: Agent 팀 (우리)
- **사용하는 사람**: 모든 사용자
- **핵심 구현**: ReAct 실행 엔진 + 도구 세트 + LLM 연동

### 2.2 커스텀 에이전트 배포 (Bring Your Own Agent) - P1

사용자/개발자가 직접 코드로 만든 에이전트를 우리 샌드박스에서 실행한다.

```
개발자가 Python으로 에이전트 코드 작성 → Git push
→ 플랫폼이 자동으로 Docker 빌드 → 샌드박스에서 실행
```

- **만드는 사람**: 외부 개발자
- **사용하는 사람**: 개발자 본인 또는 공유 받은 사용자
- **핵심 구현**: Git → Docker 자동 빌드 파이프라인 + agent.yaml 규약

### 2.3 기존 에이전트 셀프호스팅 (Agent Marketplace) - P2

이미 존재하는 오픈소스 에이전트(CrewAI, AutoGPT 등)를 우리 플랫폼에서 실행한다.

```
오픈소스 에이전트를 Docker 이미지로 패키징 → 갤러리에 등록
→ 사용자가 골라서 클릭 한 번으로 샌드박스에서 실행
```

- **만드는 사람**: 오픈소스 커뮤니티 / Agent 팀이 패키징
- **사용하는 사람**: 모든 사용자
- **핵심 구현**: 에이전트 갤러리 + 이미지 관리 + 검증 프로세스

## 3. Current vs Target

### 현재 (Single-turn Chat)

```
사용자 → 메시지 → TrackedModel.Call(prompt) → 텍스트 응답 → 끝
                  (도구 미사용, GenerateContent 미사용, 1턴으로 종료)
```

현재 코드 (`manager.go:34`):
```go
response, err := s.trackedModel.Call(ctx, message) // string → string, 도구 호출 불가
```

### 목표 (Autonomous Agent)

```
사용자 → 작업 지시 → AgentExecutor.Run():
                      ┌──────────────────────────┐
                      │ 1. GenerateContent + Tools│
                      │ 2. 도구 호출 감지         │
                      │ 3. Sandbox에서 도구 실행  │
                      │ 4. 결과를 메시지에 추가    │
                      │ 5. 완료? → 보고           │
                      │    미완료? → 1로 반복      │
                      └──────────────────────────┘
```

## 4. Agent Execution Model (P0: 범용 에이전트)

### 4.1 대화 단계 (Clarification Phase)

에이전트가 작업을 시작하기 전, 요구사항이 불명확하면 사용자와 대화를 주고받는다. 이 단계에서는 기존 `AgentSession.Chat()`을 그대로 사용한다.

```
사용자: "웹사이트 만들어줘"
에이전트: "어떤 종류의 웹사이트인가요? 포트폴리오, 블로그, 쇼핑몰?"
사용자: "포트폴리오, 미니멀한 디자인으로"
에이전트: "기술 스택은? React + Tailwind로 할까요?"
사용자: "좋아, 진행해"
→ 에이전트가 자율 실행 시작
```

### 4.2 자율 실행 단계 (Execution Phase)

사용자가 "진행해"라고 하면, `AgentExecutor.Run()`이 ReAct 루프로 자율 실행한다.

```
ReAct Loop:
  Thought: "먼저 React 프로젝트를 초기화해야 해"
  Action:  shell("npx create-react-app portfolio --template typescript")
  Observation: "프로젝트 생성 완료"
  
  Thought: "Tailwind CSS를 설치해야 해"
  Action:  shell("npm install -D tailwindcss postcss autoprefixer")
  Observation: "설치 완료"
  
  Thought: "메인 페이지 컴포넌트를 작성해야 해"
  Action:  write_file("src/App.tsx", "...")
  Observation: "파일 작성 완료"
  
  ... (반복)
  
  Thought: "빌드 성공, 모든 작업 완료"
  → FINISH (도구 호출 없는 최종 응답)
```

### 4.3 보고 단계 (Reporting Phase)

에이전트가 완료되면 결과를 구조화된 형태로 제공한다.

```json
{
  "status": "completed",
  "summary": "React + Tailwind 포트폴리오 웹사이트 생성 완료",
  "artifacts": [
    { "type": "git_repo", "path": "/workspace/portfolio" },
    { "type": "screenshot", "url": "..." }
  ],
  "steps_taken": 15,
  "tokens_used": 12500,
  "duration": "3m 42s"
}
```

## 5. Architecture

### 5.1 실행 흐름

```
┌─────────────┐     ┌──────────────┐     ┌─────────────────────┐
│   Web UI    │────▶│  API Server  │────▶│   AgentManager      │
│  (React)    │◀────│  (Go Fiber)  │◀────│                     │
└─────────────┘     └──────────────┘     │  ┌─ AgentSession    │
                         │               │  │  (Chat Mode)     │
                         │               │  ├─ AgentExecutor   │
                    GET /tasks/:id/steps  │  │  (Execute Mode)  │
                    (폴링)                │  └──────────────────│
                                         └─────────┬───────────┘
                                                    │
                                          ┌─────────▼───────────┐
                                          │   Sandbox Pod (K8s) │
                                          │                     │
                                          │  SandboxToolSet:    │
                                          │  ┌─ Shell ────────┐ │
                                          │  ├─ File I/O ─────┤ │
                                          │  ├─ Git ──────────┤ │
                                          │  ├─ Python ───────┤ │
                                          │  ├─ Playwright ───┤ │
                                          │  └─ Network ──────┘ │
                                          └─────────────────────┘
```

### 5.2 AgentManager: Chat과 Execute 공존

기존 `AgentSession`(Chat용)은 유지하고, `AgentExecutor`(자율 실행용)를 추가한다. `AgentManager`가 모드에 따라 디스패치한다.

```go
// AgentManager에 추가되는 메서드

// SendMessage - Chat Mode (기존, 유지)
// 사용자와 대화, 요구사항 명확화
func (m *AgentManager) SendMessage(ctx, sessionID, content) (*ConversationMessage, error)

// ExecuteTask - Execute Mode (신규)
// 자율 실행 시작, 백그라운드에서 실행
func (m *AgentManager) ExecuteTask(ctx, sessionID, taskDescription) (*Task, error) {
    // 1. Task 레코드 생성 (status: running)
    // 2. AgentExecutor 생성
    // 3. 백그라운드 고루틴으로 executor.Run() 실행
    // 4. Task ID 즉시 반환 (클라이언트는 폴링으로 진행 상황 확인)
}

// StopExecution - 실행 중단
func (m *AgentManager) StopExecution(ctx, taskID) error
```

**AgentManager 내부 구조** (executor 라이프사이클 관리):

```go
type AgentManager struct {
    // ... 기존 필드 (sessions, registry, etc.)
    
    // Execute Mode 추적
    executors   map[string]*AgentExecutor     // taskID → executor
    cancelFuncs map[string]context.CancelFunc // taskID → cancel function
    execMu      sync.RWMutex
}

func (m *AgentManager) ExecuteTask(ctx, sessionID, task) (*Task, error) {
    // 단일 Lock으로 check + register를 원자적으로 수행 (TOCTOU 방지)
    m.execMu.Lock()
    for _, exec := range m.executors {
        if exec.sessionID == sessionID {
            m.execMu.Unlock()
            return nil, errors.New("session already has a running execution")
        }
    }
    
    execCtx, cancel := context.WithCancel(ctx)
    m.executors[taskID] = executor
    m.cancelFuncs[taskID] = cancel
    m.execMu.Unlock()
    
    // 백그라운드 실행
    go func() {
        defer func() {
            m.execMu.Lock()
            delete(m.executors, taskID)
            delete(m.cancelFuncs, taskID)
            m.execMu.Unlock()
        }()
        executor.Run(execCtx, task)
    }()
    
    return taskRecord, nil
}

func (m *AgentManager) StopExecution(ctx, taskID) error {
    m.execMu.RLock()
    cancel, ok := m.cancelFuncs[taskID]
    m.execMu.RUnlock()
    if !ok { return errors.New("execution not found") }
    cancel() // context cancel → executor의 Run() 루프 종료
    return nil
}
```

### 5.3 AgentExecutor (핵심 컴포넌트)

```go
type AgentExecutor struct {
    llm          llms.Model             // TrackedModel (GenerateContent 사용)
    tools        []tools.Tool           // Sandbox 연동 도구
    sandboxID    string
    sandboxMgr   *sandbox.Manager
    maxSteps     int                    // 기본 50
    maxDuration  time.Duration          // 기본 30분
    stepRepo     *repository.StepRepository
    auditRepo    *repository.ConversationRepository
    systemPrompt string
}

func (e *AgentExecutor) Run(ctx context.Context, task string) (*ExecutionResult, error) {
    ctx, cancel := context.WithTimeout(ctx, e.maxDuration)
    defer cancel()
    
    // GenerateContent를 사용하여 도구 정의를 LLM에 전달
    messages := []llms.MessageContent{
        llms.TextParts(llms.ChatMessageTypeSystem, e.systemPrompt),
        llms.TextParts(llms.ChatMessageTypeHuman, task),
    }
    
    // langchaingo의 llms.WithTools()를 사용하여 도구를 LLM에 알림
    toolDefs := convertToLLMTools(e.tools)
    
    for step := 0; step < e.maxSteps; step++ {
        // 1. LLM 호출 (GenerateContent + 도구 정의)
        resp, err := e.llm.GenerateContent(ctx, messages, llms.WithTools(toolDefs))
        if err != nil {
            e.saveStep(step, "error", "", "", err.Error())
            return nil, err
        }
        
        // 2. 도구 호출 확인
        choice := resp.Choices[0]
        if len(choice.ToolCalls) > 0 {
            // 중요: assistant 메시지(tool call request)를 먼저 추가해야 langchaingo가 컨텍스트를 유지함
            messages = append(messages, assistantToolCallMessage(choice))
            
            // 도구 실행 (Sandbox 안에서)
            for _, tc := range choice.ToolCalls {
                e.saveStep(step, "action", tc.FunctionCall.Name, tc.FunctionCall.Arguments, "")
                
                result, err := e.executeToolInSandbox(ctx, tc)
                if err != nil {
                    // 도구 실패: LLM에 에러 전달 (self-correction)
                    result = fmt.Sprintf("Error: %v", err)
                }
                
                e.saveStep(step, "observation", tc.FunctionCall.Name, "", result)
                
                // 도구 결과를 메시지에 추가
                messages = append(messages, toolResultMessage(tc.ID, result))
            }
            continue
        }
        
        // 3. 도구 호출 없음 = 최종 응답 (완료)
        e.saveStep(step, "finish", "", "", choice.Content)
        return &ExecutionResult{
            Status: "completed",
            Output: choice.Content,
            Steps:  step + 1,
        }, nil
    }
    
    return &ExecutionResult{Status: "max_steps_reached"}, nil
}
```

**LLM 호출 마이그레이션 경로**:

현재 `TrackedModel`은 `Call(string)string`과 `GenerateContent([]MessageContent)` 모두 구현.
- Chat Mode: `Call()` 유지 (단순 텍스트 대화)
- Execute Mode: `GenerateContent()` 사용 (도구 호출 포함)

`billing/tracker.go`의 `GenerateContent()`가 이미 사용량 추적을 포함하므로 추가 수정 불필요.

### 5.4 Sandbox 연동 도구 (전체 도구별 래핑 전략)

현재 모든 도구가 호스트에서 `os.ReadFile`, `exec.Command` 등으로 로컬 실행됨. `SandboxToolSet`을 도입하여 모든 실행을 Sandbox Pod 안으로 이동한다.

```go
// SandboxToolSet - sandboxID에 바인딩된 도구 세트 생성
func CreateSandboxToolSet(sandboxID string, mgr *sandbox.Manager, toolNames []string) []tools.Tool {
    var result []tools.Tool
    for _, name := range toolNames {
        switch name {
        case "shell":
            result = append(result, &SandboxShellTool{sandboxID, mgr})
        case "read_file":
            result = append(result, &SandboxFileReadTool{sandboxID, mgr})
        case "write_file":
            result = append(result, &SandboxFileWriteTool{sandboxID, mgr})
        case "list_files":
            result = append(result, &SandboxListFilesTool{sandboxID, mgr})
        case "search":
            result = append(result, &SandboxSearchTool{sandboxID, mgr})
        case "git":
            result = append(result, &SandboxGitTool{sandboxID, mgr})
        case "python_exec":
            result = append(result, &SandboxPythonTool{sandboxID, mgr})
        case "web_browse":
            result = append(result, &SandboxWebBrowseTool{sandboxID, mgr})
        }
    }
    return result
}
```

**Tool Name 매핑**: `agent.yaml`의 spec name(`read_file`, `write_file`)과 `tools.go`의 `.Name()` 반환값(`file_read`, `file_write`)은 `CreateToolsFromSpec()`의 switch 문에서 매핑된다. `SandboxToolSet`도 동일한 spec name을 사용하므로, LLM이 보는 tool name은 항상 spec name 기준이다.

**도구별 Sandbox 실행 전략:**

| 도구 | Sandbox 내 실행 방법 |
|------|---------------------|
| `shell` | `ExecInSandbox(ctx, id, []string{"sh", "-c", command})` |
| `read_file` | `ExecInSandbox(ctx, id, []string{"cat", path})` |
| `write_file` | `ExecInSandbox(ctx, id, []string{"sh", "-c", "echo '$CONTENT' > path"})` (base64 인코딩 사용) |
| `list_files` | `ExecInSandbox(ctx, id, []string{"ls", "-la", path})` |
| `search` | `ExecInSandbox(ctx, id, []string{"grep", "-rn", pattern, path})` |
| `git` | `ExecInSandbox(ctx, id, []string{"git", operation, ...args})` |
| `python_exec` | `ExecInSandbox(ctx, id, []string{"python3", "-c", code})` |
| `web_browse` | `ExecInSandbox(ctx, id, []string{"node", "-e", playwrightScript})` (Playwright) |

`write_file`의 대용량 콘텐츠 처리:
```go
func (t *SandboxFileWriteTool) Call(ctx context.Context, input string) (string, error) {
    // base64로 인코딩하여 특수문자/줄바꿈 안전하게 전달
    encoded := base64.StdEncoding.EncodeToString([]byte(content))
    cmd := fmt.Sprintf("echo '%s' | base64 -d > %s", encoded, path)
    return t.mgr.ExecInSandbox(ctx, t.sandboxID, []string{"sh", "-c", cmd})
}
```

### 5.5 실시간 진행 상황

에이전트가 실행하는 동안 매 단계를 DB에 저장. UI가 폴링으로 조회.

```
UI: GET /api/v1/tasks/{id}/steps?after={last_step_id} (증분 조회)

┌──────────────────────────────────────┐
│ Step 1: 🤔 React 프로젝트 초기화...  │
│ Step 2: ⚡ shell: npx create-react..│
│ Step 3: ✅ 프로젝트 생성 완료        │
│ Step 4: 🤔 Tailwind 설치 중...       │
│ Step 5: ⚡ shell: npm install ...    │
│ ...                        [실행 중] │
│                                      │
│ [■ 중단] 버튼                        │
└──────────────────────────────────────┘
```

### 5.6 API 엔드포인트 (P0 신규)

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/sessions/{id}/execute` | 자율 실행 시작 (Task 생성 + 반환) |
| POST | `/api/v1/tasks/{id}/stop` | 실행 중단 |
| GET | `/api/v1/tasks/{id}/steps` | 실행 단계 로그 전체 조회 |
| GET | `/api/v1/tasks/{id}/steps?after={step_id}` | 증분 조회 (폴링) |

**POST /sessions/{id}/execute**

Request:
```json
{
  "task": "React + Tailwind로 포트폴리오 사이트를 만들어줘"
}
```

Response `201`:
```json
{
  "task_id": "task-xxx",
  "status": "running",
  "message": "자율 실행이 시작되었습니다. GET /tasks/{task_id}/steps로 진행 상황을 확인하세요."
}
```

**GET /tasks/{id}/steps**

Response `200`:
```json
{
  "steps": [
    { "id": "step-1", "step_number": 1, "step_type": "action", "tool_name": "shell", "tool_input": "npx create-react-app ...", "tool_output": "...", "created_at": "..." },
    { "id": "step-2", "step_number": 2, "step_type": "observation", "content": "프로젝트 생성 완료", "created_at": "..." }
  ],
  "task_status": "running",
  "count": 2
}
```

## 6. User Interaction Modes

`AgentManager`가 모드에 따라 `AgentSession`(Chat) 또는 `AgentExecutor`(Execute)를 디스패치한다.

### Mode 1: Chat (기존 AgentSession.Chat())
요구사항 명확화. 사용자와 멀티턴 대화.
API: `POST /conversations/{id}/messages`

### Mode 2: Execute (신규 AgentExecutor.Run())
사용자가 "진행해"라고 하면 자율 실행 시작.
API: `POST /sessions/{id}/execute`
실행 중 UI는 `GET /tasks/{id}/steps`를 폴링하여 실시간 로그 표시.
중단: `POST /tasks/{task_id}/stop`

### Mode 3: Review (Chat Mode로 복귀)
실행 완료 후 결과 확인. 추가 수정 요청 시 Chat Mode에서 대화 후 다시 Execute.
API: `POST /conversations/{id}/messages` (기존과 동일)

```
[Chat] → 대화 → "진행해" → [Execute] → 완료 → [Review/Chat] → "수정해줘" → [Execute] → ...
```

## 7. Agent Creation Methods

에이전트를 만드는 3가지 방법을 제공한다. 모든 에이전트는 동일한 샌드박스에서 실행된다.

### 7.1 Lv.1: 프롬프트 기반 (UI Builder)

일반 사용자가 웹 UI에서 프롬프트 + 도구 선택으로 간단한 에이전트를 만든다.
이미 `AgentBuilderPage.tsx`와 `POST /api/v1/agents` API로 구현됨.

- **실행 이미지**: 기본 런타임 이미지 (`agent-runtime:latest`)
- **적합한 작업**: 코드 리뷰, 간단한 코드 생성, 파일 분석
- **한계**: 복잡한 멀티스텝 워크플로우나 외부 서비스 연동이 어려움

### 7.2 Lv.2: 워크플로우 기반 (n8n in Sandbox)

코딩 없이 복잡한 멀티스텝 작업을 구성한다. n8n을 샌드박스 안에서 실행하여 시각적 워크플로우 빌더를 제공.

- **실행 이미지**: n8n이 포함된 런타임 이미지
- **적합한 작업**: 크롤링 → 분석 → 슬랙 전송, 스케줄 기반 반복 작업
- **구현**: 샌드박스 생성 시 n8n 런타임 이미지를 선택하면, n8n UI에 접근하여 워크플로우를 구성

### 7.3 Lv.3: 코드 기반 (Git Repo + Auto Build)

개발자가 Python/Node.js/Go로 에이전트를 직접 코딩하고, Git repo를 플랫폼에 연결한다. 플랫폼이 자동으로 Docker 이미지를 빌드하여 샌드박스에서 실행.

#### Repo 구조 (규약)

```
my-news-agent/
├── agent.yaml          # 필수: 메타데이터 + 입출력 정의
├── main.py             # 필수: 진입점 (Agent 클래스)
├── requirements.txt    # 선택: 의존성 (없으면 기본만)
└── Dockerfile          # 선택: 없으면 플랫폼이 runtime에서 자동 생성
```

#### agent.yaml (필수)

```yaml
name: News Analyzer
description: 뉴스를 크롤링하고 분석하여 슬랙에 전송
version: 1.0.0
runtime: python          # python | node | go

# 진입점
entrypoint: main.py

# 에이전트가 받는 입력 (UI에서 폼으로 표시)
inputs:
  - name: topic
    type: string
    description: 분석할 뉴스 토픽
    required: true
  - name: slack_channel
    type: string
    default: "#general"

# 에이전트가 내보내는 결과
outputs:
  - name: summary
    type: string
  - name: article_count
    type: number

# 필요한 권한
permissions:
  network: true           # 외부 네트워크 접근 허용
  max_duration: 10m       # 최대 실행 시간
```

#### main.py (필수, Agent SDK 사용)

```python
from agent_sdk import Agent, Context

class NewsAnalyzer(Agent):
    def run(self, ctx: Context) -> dict:
        topic = ctx.inputs["topic"]
        channel = ctx.inputs["slack_channel"]

        # 1. 뉴스 크롤링
        ctx.log("뉴스 크롤링 시작...")
        articles = self.crawl_news(topic)
        ctx.log(f"크롤링 완료: {len(articles)}건")

        # 2. LLM으로 분석 (플랫폼이 제공하는 LLM 클라이언트)
        summary = ctx.llm.chat(f"다음 뉴스를 분석해줘:\n{articles}")
        ctx.log("분석 완료")

        # 3. 슬랙 전송
        ctx.log(f"슬랙 {channel}에 전송 중...")
        self.send_to_slack(channel, summary)

        # 4. 결과 파일 저장
        ctx.save_artifact("report.md", summary)

        return {"summary": summary, "article_count": len(articles)}

    def crawl_news(self, topic):
        import requests
        # 크롤링 로직...
        pass

    def send_to_slack(self, channel, message):
        import requests
        # Slack Webhook 호출...
        pass
```

#### Agent SDK (`agent_sdk`)

플랫폼이 제공하는 경량 Python 라이브러리. 에이전트가 플랫폼과 통신하는 인터페이스.

| API | 설명 |
|-----|------|
| `ctx.inputs` | 사용자가 입력한 값 (agent.yaml의 inputs 기반) |
| `ctx.log(message)` | 실시간 로그 (UI에 표시, execution_steps에 저장) |
| `ctx.llm.chat(prompt)` | 플랫폼의 LLM 호출 (사용자 API 키 사용, 사용량 추적) |
| `ctx.save_artifact(name, content)` | 결과 파일 저장 (사용자가 다운로드 가능) |
| `ctx.get_secret(key)` | 사용자가 등록한 시크릿 조회 (Slack token 등) |

SDK는 PyPI에 배포: `pip install agent-sandbox-sdk`

#### Agent SDK <-> Platform 통신

Sandbox Pod 안에서 실행되는 Agent SDK는 **sidecar proxy** (localhost:9090)를 통해 플랫폼과 통신한다. Sidecar는 Pod 생성 시 자동 주입.

| SDK 호출 | HTTP 요청 (sidecar) | 플랫폼 처리 |
|----------|---------------------|------------|
| `ctx.log(msg)` | `POST localhost:9090/log` | execution_steps INSERT |
| `ctx.llm.chat(prompt)` | `POST localhost:9090/llm` | TrackedModel.GenerateContent (사용량 추적) |
| `ctx.save_artifact(name, content)` | `POST localhost:9090/artifact` | S3/MinIO 업로드 (향후), 로컬 PVC (MVP) |
| `ctx.get_secret(key)` | `GET localhost:9090/secret?key=` | user_secrets 테이블 조회 (복호화) |

**인증**: Pod 생성 시 `AGENT_TOKEN` 환경변수 주입 (JWT, task_id claim 포함). SDK가 모든 요청에 Bearer 토큰으로 첨부.

**Sidecar 컨테이너 Pod Spec**: `k8s_client.go`의 `CreateSandboxPod` 확장 시, 에이전트 컨테이너 + sidecar 프록시 컨테이너를 함께 정의:

```go
// Pod에 sidecar 추가 (CreateSandboxPod 확장)
containers := []corev1.Container{
    {Name: "agent", Image: agentImage, ...},
    {
        Name:  "sdk-proxy",
        Image: "agent-sandbox/sdk-proxy:latest",
        Ports: []corev1.ContainerPort{{ContainerPort: 9090}},
        Env: []corev1.EnvVar{
            {Name: "AGENT_TOKEN", Value: jwt},
            {Name: "PLATFORM_API_URL", Value: "http://agent-sandbox-api:8080"},
        },
    },
}
```

#### 자동 빌드 흐름

```
1. 사용자가 Git repo URL을 플랫폼에 등록
2. 플랫폼이 repo clone
3. agent.yaml 파싱 → 메타데이터 DB 저장
4. Dockerfile 유무 확인:
   - 있으면: 그대로 사용
   - 없으면: runtime 필드로 자동 생성
5. Docker 이미지 빌드 → Registry에 push
6. 에이전트 갤러리에 등록 (사용자 본인 또는 공개)
```

자동 생성되는 Dockerfile (예: `runtime: python`):
```dockerfile
FROM python:3.11-slim
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
RUN pip install agent-sandbox-sdk
COPY . /app
CMD ["python", "/app/main.py"]
```

### 7.4 에이전트 배포 채널

| 출처 | 설명 | 이미지 |
|------|------|--------|
| 시스템 제공 | 관리자가 검증한 기본 에이전트 (갤러리) | 사전 빌드 |
| 사용자 생성 (Lv.1) | 프롬프트 기반, DB에 저장 | 기본 런타임 |
| 사용자 생성 (Lv.3) | Git repo 기반, 자동 빌드 | 커스텀 이미지 |
| 마켓플레이스 (향후) | 사용자가 만든 에이전트를 공유/판매 | 커스텀 이미지 |

## 8. Multi-Agent Teams (P1)

하나의 샌드박스 안에서 여러 에이전트가 팀으로 협업한다.

현재 `workflow.go`의 `BuildCodeReviewWorkflow()`는 **코드리뷰 전용** 그래프(creator→reviewer→scorer→bugfixer)이며, 범용 멀티에이전트 오케스트레이션이 아니다.

P1에서 이를 확장하여 **범용 팀 워크플로우 빌더**를 구현한다:

```go
// BuildAgentTeamWorkflow - 범용 에이전트 팀 그래프
// 각 노드가 독립적인 AgentExecutor 인스턴스를 갖음
func BuildAgentTeamWorkflow(agents []AgentConfig) (*graph.StateRunnable, error) {
    g := graph.NewStateGraph[TeamState]()
    
    // Orchestrator 노드: 다음 에이전트를 결정
    g.AddNode("orchestrator", "Team coordinator", orchestratorFn)
    
    // 각 에이전트를 노드로 등록
    for _, agent := range agents {
        executor := NewAgentExecutor(agent.LLM, agent.Tools, ...)
        g.AddNode(agent.ID, agent.Description, func(ctx, state) {
            result := executor.Run(ctx, state.CurrentTask)
            state.Results[agent.ID] = result
            return state, nil
        })
    }
    
    // Orchestrator가 조건부로 다음 에이전트 선택
    g.AddConditionalEdge("orchestrator", routeToNextAgent)
    
    return g.Compile()
}
```

예시:
```
사용자: "뉴스 분석해서 슬랙에 올려줘"

Orchestrator → CrawlerAgent → AnalystAgent → ReporterAgent → END
     ↑              │               │               │
     └──── 에이전트 간 결과 전달 (TeamState) ────────┘
```

## 9. Scheduled Execution (P2)

Cron 기반으로 에이전트를 주기적으로 실행. K8s CronJob으로 구현.

```yaml
schedule:
  cron: "0 9 * * *"        # 매일 아침 9시
  agent_id: "news-analyzer"
  sandbox_config:
    timeout: 10m
    network: true
  task: "오늘의 AI 뉴스를 분석해서 #ai-news 슬랙 채널에 올려줘"
```

## 10. Error Handling & Recovery

### 10.1 도구 실행 실패

```
도구 실행 실패 → 3회 재시도 (exponential backoff: 1s, 2s, 4s)
                → 여전히 실패 → LLM에 에러 메시지 전달
                → LLM이 self-correction (다른 방법 시도)
```

에러를 LLM에게 돌려주면 에이전트가 스스로 대안을 찾을 수 있다. 예: `npm install` 실패 → 에이전트가 `yarn install` 시도.

### 10.2 LLM API 에러

| 에러 | 처리 |
|------|------|
| 429 Rate Limit | exponential backoff (1s→2s→4s), 최대 3회 |
| 500/503 서버 에러 | 위와 동일 |
| 401 인증 실패 | 즉시 중단, 사용자에게 API 키 확인 요청 |
| Timeout | 30초 대기 후 재시도, 최대 2회 |

이미 `billing/tracker.go`의 `TrackedModel.GenerateContent()`에 재시도 로직이 구현되어 있음.

### 10.3 Sandbox Pod 크래시

```
Pod 크래시 감지 → execution_steps에서 마지막 성공 단계 조회
               → 새 Sandbox Pod 생성
               → rebuildMessages()로 LLM 컨텍스트 재구성
               → 마지막 성공 단계 이후부터 재개
               → 복구 불가 시: task status = "failed", 부분 결과 저장
```

**LLM 컨텍스트 재구성** (`rebuildMessages`):

`execution_steps`의 기존 필드에서 `messages []llms.MessageContent`를 재구성한다:

```go
func rebuildMessages(systemPrompt, task string, steps []ExecutionStep) []llms.MessageContent {
    messages := []llms.MessageContent{
        systemMessage(systemPrompt),
        humanMessage(task),
    }
    for _, step := range steps {
        switch step.StepType {
        case "action":
            // assistant의 tool call request 재구성
            messages = append(messages, assistantToolCallMessage(step.ToolName, step.ToolInput))
        case "observation":
            // tool result 재구성
            messages = append(messages, toolResultMessage(step.ToolName, step.ToolOutput))
        }
    }
    return messages
}
```

이 방식은 `execution_steps`에 이미 저장된 `tool_name`, `tool_input`, `tool_output`만으로 전체 대화 컨텍스트를 복원할 수 있어 별도 JSONB 스냅샷이 불필요하다.

### 10.4 실행 제한 (안전장치)

| 제한 | 기본값 | 설명 |
|------|--------|------|
| maxSteps | 50 | 최대 실행 단계 수 |
| maxDuration | 30분 | context.WithTimeout |
| 단계별 soft limit | 5분 | 단일 도구 실행 타임아웃 |
| 토큰 예산 | UsageLimit 연동 | 기존 `usage_limits` 테이블과 연동 |

기존 `models.go`의 `UsageLimit` 구조체(`max_cost`, `max_tokens`)를 `AgentExecutor`에서 참조하여 토큰 예산 초과 시 실행 중단.

### 10.5 Graceful Shutdown

```
SIGTERM 수신 → context cancel 전파
            → 현재 도구 실행 완료 대기 (최대 30초)
            → 현재 단계를 execution_steps에 저장 (step_type: "interrupted")
            → task status = "interrupted"
```

## 11. Data Model Changes

### 11.1 데이터 모델 관계

```
agents ─────┬─── tasks ─────── execution_steps
             │      │
             │      └─── tasks.result (최종 요약만)
             │
             └─── conversation_sessions ─── conversation_messages
                         │                        │
                         │                        └─── tool_calls (Chat Mode 도구 호출 이력)
                         │
                         └─── session이 task를 생성 (session_id FK)
```

**역할 분담:**
- `tasks.result`: 최종 결과 요약 (ExecutionResult JSON)
- `execution_steps`: 실행 과정의 모든 단계 (상세 로그)
- `conversation_messages.tool_calls`: Chat Mode에서의 도구 호출 이력 (별도)

### 11.2 execution_steps (신규, 005_execution_steps.sql)

```sql
CREATE TABLE IF NOT EXISTS execution_steps (
    id VARCHAR(36) PRIMARY KEY,
    task_id VARCHAR(36) NOT NULL,
    session_id VARCHAR(36),
    step_number INT NOT NULL,
    step_type VARCHAR(20) NOT NULL,    -- thought, action, observation, error, finish, interrupted
    tool_name VARCHAR(100),
    tool_input TEXT,
    tool_output TEXT,
    content TEXT,
    duration_ms INT,                   -- 도구 실행 소요 시간
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_exec_steps_task ON execution_steps(task_id, step_number);
```

### 11.3 tasks 테이블 확장 (005_execution_steps.sql에 포함)

```sql
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS execution_mode VARCHAR(20) DEFAULT 'manual';
-- 'manual': 기존 방식 (셸 명령어 직접 실행)
-- 'autonomous': AgentExecutor가 자율 실행

ALTER TABLE tasks ADD COLUMN IF NOT EXISTS session_id VARCHAR(36) REFERENCES conversation_sessions(id);
-- Execute Mode에서 session이 task를 생성할 때 연결
```

Go struct에도 추가 필요:
```go
type Task struct {
    // ... 기존 필드
    ExecutionMode string  `json:"execution_mode" db:"execution_mode"` // "manual" or "autonomous"
    SessionID     *string `json:"session_id,omitempty" db:"session_id"`
}
```

`TaskStatus`에 `interrupted` 추가:
```go
const (
    TaskStatusPending     TaskStatus = "pending"
    TaskStatusRunning     TaskStatus = "running"
    TaskStatusCompleted   TaskStatus = "completed"
    TaskStatusFailed      TaskStatus = "failed"
    TaskStatusInterrupted TaskStatus = "interrupted" // Graceful shutdown 시
)
```

### 11.4 agent_schedules (P2)

```sql
CREATE TABLE IF NOT EXISTS agent_schedules (
    id VARCHAR(36) PRIMARY KEY,
    agent_id VARCHAR(36) NOT NULL,
    owner_id VARCHAR(255) NOT NULL,
    cron_expression VARCHAR(100) NOT NULL,
    task_description TEXT NOT NULL,
    sandbox_config JSONB,
    is_active BOOLEAN DEFAULT true,
    last_run_at TIMESTAMP,
    next_run_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE CASCADE
);
```

## 12. Security & Resource Limits

### 12.1 Sandbox Pod 격리

- **Kata Containers**: MicroVM 수준 격리 (프로덕션)
- **네트워크 정책**: 에이전트 설정의 `network_access` 플래그에 따라:
  - `false`: 외부 네트워크 차단 (K8s NetworkPolicy)
  - `true`: 외부 접근 허용 (웹 크롤링 등)
- **파일시스템**: 샌드박스 내 `/workspace`만 쓰기 가능, 나머지 읽기 전용
- **시크릿**: 사용자 API 키는 Sandbox Pod에 전달되지 않음 (Control Plane에서만 사용)

### 12.2 리소스 제한

에이전트 생성 시 설정한 CPU/메모리가 K8s Pod의 `resources.limits`로 적용됨.
기존 `values.yaml`의 `sandbox.resources` 설정 활용.

## 13. Implementation Phases

### P0: 범용 에이전트 (Autonomous Single Agent)

구현 순서 (의존 관계 기반):

```
Phase 0-a (인프라 기반):
  ExecInPod 구현 → execution_steps 테이블 + StepRepository + TaskStatusInterrupted
      ↓
Phase 0-b (코어 엔진):
  SandboxToolSet (ExecInPod 의존) → AgentExecutor (SandboxToolSet + GenerateContent)
      ↓
Phase 0-c (API 연결):
  엔드포인트 3개: /sessions/{id}/execute, /tasks/{id}/stop, /tasks/{id}/steps
      ↓
Phase 0-d (사용자 경험):
  UI 실행 로그 폴링 + 중단 버튼 + Chat ↔ Execute 모드 전환
      ↓
Phase 0-e (안정성):
  에러 복구: 도구 실패 시 self-correction, Pod 크래시 시 재개
```

체크리스트:
- [ ] `k8s_client.go`의 `ExecInPod` 구현 (현재 stub, `remotecommand` SPDY 사용)
- [ ] `execution_steps` 테이블 + StepRepository + `TaskStatusInterrupted` 상태 추가
- [ ] `SandboxToolSet` 구현 (8개 도구 모두 Sandbox 내 실행)
- [ ] `AgentExecutor` 구현 (`GenerateContent` + 도구 호출 루프)
- [ ] API 엔드포인트: `/sessions/{id}/execute`, `/tasks/{id}/stop`, `/tasks/{id}/steps`
- [ ] UI: 실행 로그 폴링 표시 + 중단 버튼
- [ ] Chat → Execute → Review 모드 전환
- [ ] 에러 복구: 도구 실패 시 self-correction, Pod 크래시 시 재개

### P1: 커스텀 에이전트 배포 + 멀티 에이전트 + Git 연동
- [ ] Git 토큰 관리 (Settings에서 GitHub/GitLab 토큰 등록, AES-256-GCM 암호화 저장)
- [ ] 에이전트가 결과를 GitHub repo에 push하는 기능 (토큰을 Sandbox env로 주입)
- [ ] agent.yaml 규약 + Agent SDK (Python) 구현
- [ ] Git repo → Docker 자동 빌드 파이프라인
- [ ] `BuildAgentTeamWorkflow()` 범용 팀 그래프 빌더
- [ ] Orchestrator 패턴 (LangGraphGo StateGraph 확장)
- [ ] 에이전트 간 결과 전달 (TeamState)
- [ ] 팀 빌더 UI

### P2: 마켓플레이스 + 스케줄 실행
- [ ] 에이전트 마켓플레이스 (오픈소스 에이전트 패키징 + 갤러리)
- [ ] K8s CronJob 기반 주기적 실행
- [ ] 결과 웹훅/슬랙 알림
- [ ] 실행 히스토리 대시보드
- [ ] `agent_schedules` 테이블 + CRUD API

## 14. Key Design Decisions

1. **Chat과 Execute 공존**: `AgentSession`(Chat)과 `AgentExecutor`(Execute)가 공존. `AgentManager`가 모드에 따라 디스패치. 기존 대화 API 변경 없음.

2. **GenerateContent for Execute**: Execute Mode에서만 `GenerateContent(messages, withTools)`를 사용하여 도구 호출 포함. Chat Mode는 기존 `Call()` 유지.

3. **Sandbox 격리**: 모든 도구 실행은 K8s Pod 안에서. 호스트 파일시스템 접근 불가. `ExecInSandbox()`를 통해서만 실행.

4. **실시간 로그**: 매 단계를 `execution_steps` DB에 저장. UI가 폴링으로 증분 조회. WebSocket은 P1.

5. **Self-correction**: 도구 실행 에러를 LLM에 전달하여 에이전트가 스스로 대안을 찾도록 함. 3회 재시도 후에도 실패하면 에러 메시지를 컨텍스트에 포함.

6. **workflow.go 분리**: 현재 `BuildCodeReviewWorkflow()`는 코드리뷰 전용 유지. P1에서 `BuildAgentTeamWorkflow()`를 별도 구현.

7. **Playwright for 웹**: curl 대신 Playwright로 웹 접근. JavaScript 렌더링, 스크린샷, DOM 조작 가능. Sandbox 런타임 이미지에 Chromium + Playwright 포함.

8. **Git 통합**: 에이전트가 코드를 생성하면 자동으로 Git repo 초기화 + 커밋. 사용자가 결과를 clone 가능.
