# Autonomous Agent Architecture

에이전트가 격리된 샌드박스에서 자율적으로 작업을 수행하는 핵심 아키텍처.

## 1. Overview

사용자가 자연어로 작업을 지시하면, **Python agent-worker**가 **LangGraph StateGraph** 기반 ReAct 루프로 자율 실행한다.

```
사용자: "React로 포트폴리오 웹사이트 만들어줘"

에이전트 (ReAct Loop):
  1. Thinking: "프로젝트 구조를 설계하자"
  2. Action:  shell("npx create-react-app portfolio --template typescript")
  3. Observe: "프로젝트 생성 완료"
  4. Action:  write_file("src/App.tsx", "...")
  5. Observe: "파일 작성 완료"
  ... (TODO 완료까지 반복)
  N. Finish: "모든 작업이 완료되었습니다"
```

## 2. Two-Container Sidecar Pattern

### 2.1 Pod 구성

```
┌────────────────────── Sandbox Pod ──────────────────────┐
│                                                          │
│  ┌── agent-worker (sidecar) ──┐  ┌── runtime (main) ──┐ │
│  │  Python FastAPI             │  │  Ubuntu 22.04       │ │
│  │  LangGraph ReAct Executor   │  │  Node.js 20         │ │
│  │  Port: 9090                 │  │  Python 3            │ │
│  │                             │  │  Git, curl, etc.     │ │
│  │  POST /chat → 실행 시작     │  │                     │ │
│  │  GET /status → 상태 확인    │  │  CMD: sleep infinity │ │
│  │  POST /stop → 중단          │  │                     │ │
│  │  GET /health → 헬스체크     │  │                     │ │
│  └─────────────────────────────┘  └─────────────────────┘ │
│                                                            │
│  Shared Volume: /workspace (EmptyDir, 5Gi)                │
└────────────────────────────────────────────────────────────┘
```

### 2.2 왜 Python Sidecar인가?

| 기존 (Go worker) | 현재 (Python sidecar) |
|-------------------|----------------------|
| langchaingo로 도구 스키마 관리 복잡 | LangChain Python의 성숙한 도구 시스템 |
| GenerateContent 도구 호출 파싱 어려움 | LangGraph의 StateGraph로 ReAct 루프 구현 |
| Go에서 LLM 에코시스템 미성숙 | Python LLM 에코시스템 최고 수준 |
| 도구 결과 → LLM 포맷 변환 복잡 | Anthropic/OpenAI 프로토콜 네이티브 지원 |

### 2.3 통신 흐름

```
API Server                              agent-worker (Pod 내부)
    │                                        │
    ├── POST /chat (task content) ──────────▶│ 202 Accepted (즉시 반환)
    │                                        │
    │                                        ├── LLM API 호출
    │                                        ├── Tool 실행 (subprocess)
    │                                        │
    │◀── POST /internal/steps (callback) ────┤ 매 스텝마다 보고
    │                                        │
    │◀── POST /internal/complete (callback) ─┤ 완료/실패/중단 보고
    │                                        │
    ├── GET /status ────────────────────────▶│ 현재 상태 확인
    │                                        │
    ├── POST /stop ─────────────────────────▶│ 실행 중단
    │                                        │
    └── GET /health ────────────────────────▶│ Liveness/Readiness probe
```

## 3. ReAct Executor (LangGraph StateGraph)

### 3.1 State Graph

```python
# agent-worker/src/executor.py

graph = StateGraph(AgentState)

graph.add_node("init_context",       init_context_node)
graph.add_node("context_manager",    context_manager_node)
graph.add_node("agent_node",         agent_node)
graph.add_node("action_node",        action_node)
graph.add_node("observe_node",       observe_node)
graph.add_node("todo_tracker",       todo_tracker_node)
graph.add_node("context_checkpoint", context_checkpoint_node)
graph.add_node("turn_summary",       turn_summary_node)
graph.add_node("finish_node",        finish_node)
graph.add_node("max_steps_node",     max_steps_node)

graph.set_entry_point("init_context")
```

### 3.2 Node 흐름

```
START → init_context → context_manager → agent_node
                ↑                            │
                │                    ┌───────┴───────┐
                │              tool_calls?       no tool_calls
                │                    │               │
                │              action_node     turn_summary
                │                    │               │
                │              observe_node    finish_node → END
                │                    │
                │              todo_tracker
                │                    │
                │         ┌──────────┴──────────┐
                │    active TODOs?         no TODOs
                │         │                     │
                │    context_checkpoint    (max_steps 도달?)
                │         │                     │
                │    (token > 80K?)         turn_summary
                │    YES → END (restart)        │
                │    NO → context_manager   max_steps_node → END
                └────────────────┘
```

### 3.3 핵심 메커니즘

#### TODO 기반 실행

```markdown
# /workspace/todo.md (에이전트가 자동 생성)
- [x] React 프로젝트 초기화
- [x] Tailwind CSS 설치
- [ ] 메인 페이지 컴포넌트 작성   ← 미완료 항목 있음 → max_steps 무시
- [ ] 라우팅 설정
```

- `todo_tracker` 노드가 `/workspace/todo.md`를 파싱
- 미완료 항목(`- [ ]`)이 있으면 → `context_manager`로 돌아가 계속 실행
- 모든 항목 완료(`- [x]`)면 → `finish_node`로 종료
- TODO가 없고 max_steps 도달 → `max_steps_node`로 종료

#### 컨텍스트 관리

1. **Restorable Compression** (10스텝마다):
   - 오래된 ToolMessage의 상세 내용을 요약으로 압축
   - 최근 4개 ToolMessage는 유지
   - in-place 업데이트로 메시지 수 유지

2. **Spill-to-File** (8,000자 초과):
   - tool output이 너무 길면 `/workspace/.agent_output/step_N_tool.txt`에 저장
   - 컨텍스트에는 미리보기 (1,000자) + 파일 경로만 포함

3. **Invisible Restart** (토큰 80,000 초과):
   - 현재 상태 + 작업 요약을 파일에 저장
   - 자동 재시작 (사용자에게 투명)
   - 새 컨텍스트에 요약 + `todo.md` + 파일 트리 주입

#### 비동기 도구 실행

```python
# tool.invoke() 대신 ainvoke() 사용 → 이벤트 루프 블로킹 방지
raw_result = await tool.ainvoke(tool_args)
```

- `subprocess.run()` 기반 도구가 동기적이지만, `ainvoke()`가 thread pool에서 실행
- `/health` 엔드포인트가 항상 응답 가능 (Liveness probe)

## 4. Agent Tools (10개)

| 도구 | Pydantic Schema | 실행 방식 |
|------|----------------|----------|
| `shell` | `ShellInput(command)` | `subprocess.run(["sh", "-c", cmd], timeout=60)` |
| `read_file` | `ReadFileInput(path, offset?, limit?)` | `open(path).read()` (10K char limit) |
| `write_file` | `WriteFileInput(path, content)` | `open(path, 'w').write(content)` |
| `list_files` | `ListFilesInput(path, recursive?)` | `os.walk()` or `os.listdir()` |
| `search` | `SearchInput(pattern, path?, include?)` | `subprocess: grep -rn` |
| `git` | `GitInput(command)` | `subprocess: git {command}` |
| `python_exec` | `PythonExecInput(code)` | `subprocess: python3 -c` |
| `web_browse` | `WebBrowseInput(url)` | `subprocess: curl -sL` |
| `search_replace` | `SearchReplaceInput(path, old_str, new_str)` | `str.replace()` in Python |
| `insert_after` | `InsertAfterInput(path, anchor, content)` | Find anchor + insert after |

## 5. Callback System

agent-worker가 매 스텝마다 API Server에 콜백:

### POST /internal/steps

```json
{
  "sandbox_id": "uuid",
  "task_id": "uuid",
  "session_id": "uuid",
  "step_type": "assistant",
  "content": "React 프로젝트를 초기화하겠습니다.",
  "tool_name": "shell",
  "tool_input": "{\"command\": \"npx create-react-app ...\"}",
  "tool_output": "프로젝트 생성 완료",
  "input_tokens": 1500,
  "output_tokens": 320,
  "model": "claude-sonnet-4-20250514"
}
```

### POST /internal/complete

```json
{
  "sandbox_id": "uuid",
  "task_id": "uuid",
  "session_id": "uuid",
  "status": "completed",
  "output": "모든 작업이 완료되었습니다.",
  "steps": 15,
  "input_tokens": 45000,
  "output_tokens": 12000,
  "error": null
}
```

**재시도 정책**: 3회 재시도, exponential backoff (1s, 2s, 4s)

## 6. K8s Pod Configuration

### 6.1 리소스 기본값

| 항목 | agent-worker | runtime |
|------|-------------|---------|
| CPU Limit | 2 | 2 |
| Memory Limit | 1Gi | 1Gi |
| CPU Request | 500m | 200m |
| Memory Request | 512Mi | 256Mi |
| Storage | 5Gi (shared EmptyDir) | |

### 6.2 Probes

```yaml
# agent-worker container
readinessProbe:
  httpGet:
    path: /health
    port: 9090
  initialDelaySeconds: 5
  periodSeconds: 10
  timeoutSeconds: 5
  failureThreshold: 6

livenessProbe:
  httpGet:
    path: /health
    port: 9090
  initialDelaySeconds: 30
  periodSeconds: 30
  timeoutSeconds: 10
  failureThreshold: 5    # 30s * 5 = 150s before kill
```

### 6.3 Restart Policy

```yaml
spec:
  restartPolicy: Always    # agent-worker 종료 시 자동 재시작
```

### 6.4 Security Context

```yaml
securityContext:
  capabilities:
    drop: [NET_RAW, SYS_ADMIN, SYS_PTRACE, MKNOD]
```

- sudo 허용 (패키지 설치 목적)
- Docker-in-Docker 비허용 (보안상 unshare 차단)
- 프로덕션: Kata Containers MicroVM로 추가 격리

## 7. Error Handling

### 7.1 도구 실행 실패

- 에러 메시지를 LLM에 전달 → 에이전트가 self-correction
- 예: `npm install` 실패 → 에이전트가 `pip install` 시도

### 7.2 LLM API 에러

| 에러 | 처리 |
|------|------|
| 429 Rate Limit | 30초 대기 후 재시도, 최대 3회 |
| 500/503 서버 에러 | exponential backoff 재시도 |
| 401 인증 실패 | 즉시 중단 |
| tool_use ID mismatch | 컨텍스트에서 orphan tool_use 제거 후 재시도 |

### 7.3 agent-worker 종료

```
agent-worker 종료 (OOM, 크래시 등)
  → K8s Liveness probe 감지 (150초 내)
  → RestartPolicy: Always → 자동 재시작
  → /health 200 → 새 작업 수신 가능
```

### 7.4 Graceful Shutdown

```
SIGTERM 수신 → uvicorn shutdown
  → asyncio.CancelledError 전파
  → executor: 현재 스텝 정보 저장
  → callback: POST /internal/complete (status: "interrupted")
  → 프로세스 종료
```

## 8. User Interaction Modes

```
[Chat] → 대화 → "진행해" → [Execute] → 완료 → [Review/Chat] → "수정해줘" → [Execute]
```

### Mode 1: Chat
- 사용자와 멀티턴 대화
- API: `POST /conversations/:id/messages`
- Agent-worker에 `POST /chat` 전송

### Mode 2: Execute (Autonomous)
- ReAct 루프로 자율 실행
- Frontend: `GET /conversations/:id/messages` 폴링
- 실시간 스텝 표시 (thinking → action → observation)

### Mode 3: Review
- 실행 완료 후 결과 확인
- Chat Mode로 복귀하여 추가 수정 요청

## 9. Skills System Integration

### 9.1 Method A: Agent-Installed Dependencies

에이전트가 SKILL.md를 읽고 필요한 패키지를 직접 설치:

```
1. API Server: SKILL.md + scripts/ → tar → kubectl exec stdin → Pod에 복사
2. Agent: /workspace/.skills/pptx/SKILL.md 읽기
3. Agent: SKILL.md의 설치 지침에 따라 패키지 설치
4. Agent: 스킬 활용하여 작업 수행
```

### 9.2 기본 제공 스킬

| 스킬 | 트리거 | 핵심 기능 |
|------|--------|----------|
| pptx | presentation, slides | MD → PPTX 변환 (Node.js pptxgenjs), python-pptx |
| docx | document, Word | python-docx, LibreOffice PDF 변환 |
| xlsx | spreadsheet, Excel | openpyxl, 차트 생성, CSV 변환 |
| pdf | PDF | PyPDF2, reportlab, poppler-utils |

## 10. Implementation Phases

### ✅ P0: 자율 에이전트 (Completed)

- [x] Two-container sidecar pattern
- [x] Python ReAct executor (LangGraph)
- [x] 10 agent tools
- [x] Callback system (steps + complete)
- [x] Context management (compression, restart, spill)
- [x] TODO-driven execution
- [x] Liveness/Readiness probes
- [x] Async tool execution
- [x] Skills system
- [x] File explorer + download
- [x] Real-time step polling UI

### P1: Custom Agent + Multi-Agent
- [ ] Agent SDK (Python)
- [ ] Git → Docker auto-build pipeline
- [ ] Multi-agent team workflow
- [ ] Agent-to-agent communication

### P2: Marketplace + Schedule
- [ ] Agent marketplace
- [ ] CronJob scheduled execution
- [ ] Webhook/Slack notifications
