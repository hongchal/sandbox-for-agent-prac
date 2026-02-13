# Agent Sandbox Platform - Technical Specification

## 1. Overview

### 1.1 Product Vision

에이전트에게 작업을 맡기면, **격리된 샌드박스에서 자율적으로 수행하고 결과를 제공**하는 플랫폼.

### 1.2 플랫폼이 제공하는 3가지

| # | 기능 | 우선순위 | 상태 |
|---|------|---------|------|
| 1 | **범용 에이전트** | P0 | ✅ 구현 완료 |
| 2 | **커스텀 에이전트 배포** | P1 | 설계 완료 |
| 3 | **에이전트 마켓플레이스** | P2 | 미착수 |

### 1.3 Core Value Proposition

- **Safety**: K8s Pods + Kata Containers (MicroVM) 격리. 호스트 접근 불가
- **Autonomy**: LangGraph ReAct 루프로 에이전트가 자율적으로 작업 수행 (TODO 완료까지)
- **BYOK**: 사용자가 자기 API 키를 등록하여 사용
- **Observability**: 에이전트 실행 과정을 실시간으로 확인 가능
- **Skills**: 파일 기반 스킬 시스템으로 에이전트 능력 확장

---

## 2. System Architecture

### 2.1 Two-Container Sidecar Pattern

샌드박스 Pod는 두 개의 컨테이너로 구성:

```
┌──────────────────────── Sandbox Pod ────────────────────────────┐
│                                                                  │
│  ┌─── agent-worker (sidecar) ───┐  ┌─── runtime (main) ──────┐  │
│  │  Python / FastAPI / LangGraph │  │  Ubuntu 22.04            │  │
│  │  Port: 9090                   │  │  Node.js, Python, Git    │  │
│  │                               │  │  sleep infinity          │  │
│  │  POST /chat    → ReAct 실행   │  │                          │  │
│  │  GET  /status  → 상태 확인    │  │  /workspace (shared)     │  │
│  │  POST /stop    → 실행 중단    │  │                          │  │
│  │  GET  /health  → 헬스 체크    │  │                          │  │
│  └───────────────────────────────┘  └──────────────────────────┘  │
│                                                                    │
│  Volume: /workspace (EmptyDir, 5Gi)                               │
└────────────────────────────────────────────────────────────────────┘
```

### 2.2 Communication Flow

```
User → Web UI → API Server → AgentManager.SendMessageAsync()
                                    │
                                    ├─ Save user message to DB
                                    ├─ Create task record
                                    ├─ POST /chat to agent-worker (202 Accepted)
                                    │
                              agent-worker runs ReAct loop:
                                    │
                                    ├─ LLM API call (Anthropic/OpenAI)
                                    ├─ Tool execution (subprocess)
                                    ├─ POST /internal/steps → API Server (callback)
                                    ├─ ... (repeat)
                                    └─ POST /internal/complete → API Server
                                    │
                              Frontend polls:
                                    │
                                    ├─ GET /conversations/:id/messages
                                    └─ GET /tasks/:id/steps
```

### 2.3 Data Flow Diagram

```
┌──────────┐     ┌──────────┐     ┌──────────────┐     ┌──────────────┐
│  Web UI  │────▶│ API Server│────▶│ AgentManager  │────▶│ AgentClient  │
│ (React)  │◀────│ (Go/Fiber)│◀────│               │     │ (HTTP→Pod)   │
└──────────┘     └────┬─────┘     └───────────────┘     └──────┬───────┘
                      │                                         │
                      ▼                                         ▼
               ┌──────────┐                            ┌───────────────┐
               │PostgreSQL│                            │  Sandbox Pod  │
               │          │◀── callback ──────────────│  agent-worker │
               └──────────┘                            └───────────────┘
```

---

## 3. Core Features (Implemented)

### 3.1 Agent Management
- **시스템 템플릿**: `agents/` 디렉토리의 YAML + Markdown 파일 (서버 시작 시 로드)
- **사용자 생성**: Agent Builder UI 또는 API로 생성, DB에 저장
- `owner_id IS NULL` → 시스템 템플릿, `owner_id != NULL` → 사용자 생성

### 3.2 Sandbox Lifecycle

**Statuses**: `creating` → `running` → `stopped` | `owned`

- **K8s Pod 생성**: 2-container sidecar pattern (agent-worker + runtime)
- **리소스 제한**: CPU 2코어, 메모리 1Gi (기본값), 스토리지 5Gi
- **RestartPolicy**: Always (agent-worker 종료 시 자동 재시작)
- **Liveness Probe**: 30초 간격, 10초 타임아웃, 5회 실패 시 재시작

### 3.3 Autonomous Execution (ReAct Loop)

Python agent-worker가 LangGraph StateGraph로 ReAct 루프를 실행:

```
init_context → context_manager → agent_node → action_node → observe_node
                    ↑                                           │
                    │              todo_tracker ←────────────────┘
                    │                   │
                    ├───── (active TODOs) ── continue (max_steps 무시)
                    │                   │
                    │    context_checkpoint ── (token limit) → END (auto-restart)
                    │                   │
                    │         turn_summary → finish_node → END
                    │                   │
                    └─────────── max_steps_node → END
```

**핵심 동작:**
- **TODO 기반 실행**: `todo.md`에 미완료 항목이 있으면 max_steps 무시
- **컨텍스트 압축**: 10 스텝마다 오래된 ToolMessage 요약 (Restorable Compression)
- **Invisible Restart**: 토큰 80,000 초과 시 상태 저장 후 자동 재시작 (사용자에게 투명)
- **Spill-to-file**: 대용량 tool output (8,000자 초과)은 파일로 저장, 미리보기만 컨텍스트에 포함
- **비동기 도구 실행**: `await tool.ainvoke()` — 이벤트 루프 블로킹 방지

### 3.4 Conversation System
- 멀티턴 대화 세션 (세션별 모델 선택)
- BYOK API 키 필수
- 대화 메시지 영구 저장 (PostgreSQL)
- 토큰/비용 추적

### 3.5 Skills System
- 파일 기반 스킬 정의: `SKILL.md` (YAML frontmatter + 사용법) + `scripts/`
- 런타임 설치: tar over stdin으로 Pod에 파일 복사
- 에이전트가 스킬 의존성 설치 (SKILL.md 지침에 따라)
- 기본 제공: pptx, docx, xlsx, pdf

### 3.6 File Management
- 파일 탐색기 (list, content)
- 파일 다운로드 (`kubectl exec tar cf - | stream`)
- /workspace 내 파일만 접근 가능

### 3.7 Usage Tracking
- 토큰 사용량 (input/output) 추적
- 모델 가격 기반 비용 계산 (사용자가 등록한 모델 가격)
- 샌드박스별 사용량 조회

---

## 4. Data Models

### 4.1 Database Tables (9 migrations)

| Migration | Tables |
|-----------|--------|
| 001_init | agents, sandboxes, tasks |
| 002_conversations | conversation_sessions, conversation_messages |
| 003_billing | user_api_keys, model_pricing, usage_records, usage_limits |
| 004_agent_owner | agents.owner_id 추가 |
| 005_execution_steps | execution_steps + tasks 확장 |
| 006_message_task_id | conversation_messages.task_id |
| 006_session_summary | conversation_sessions.summary |
| 007_sandbox_resources | 샌드박스 리소스 추적 |
| 008_usage_sandbox_index | 사용량/샌드박스 인덱스 |
| 009_sandbox_skills | sandbox_skills 테이블 |

### 4.2 Key Models

| 모델 | 주요 필드 |
|------|----------|
| Agent | id, name, description, version, status, owner_id, spec (JSONB) |
| Sandbox | id, agent_id, owner_id, status |
| Task | id, sandbox_id, agent_id, name, description, status, result, execution_mode, session_id |
| ConversationSession | id, sandbox_id, agent_id, title, status, model_provider, model_name |
| ConversationMessage | id, session_id, role, content, tool_calls, token_usage, cost, task_id |
| ExecutionStep | id, task_id, session_id, step_number, step_type, tool_name, tool_input, tool_output, content, duration_ms |
| SandboxSkill | sandbox_id, skill_name, installed_at |

---

## 5. API Endpoints (45+ endpoints)

### Agent API (5)
| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/agents` | 에이전트 목록 |
| POST | `/api/v1/agents` | 에이전트 생성 |
| GET | `/api/v1/agents/:id` | 에이전트 조회 |
| PUT | `/api/v1/agents/:id` | 에이전트 수정 |
| DELETE | `/api/v1/agents/:id` | 에이전트 삭제 |

### Sandbox API (15+)
| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/sandboxes` | 샌드박스 생성 |
| GET | `/api/v1/sandboxes` | 샌드박스 목록 |
| GET | `/api/v1/sandboxes/:id` | 샌드박스 조회 |
| POST | `/api/v1/sandboxes/:id/claim` | 샌드박스 점유 |
| DELETE | `/api/v1/sandboxes/:id` | 샌드박스 삭제 |
| GET | `/api/v1/sandboxes/:id/files` | 파일 목록 |
| GET | `/api/v1/sandboxes/:id/files/content` | 파일 내용 |
| GET | `/api/v1/sandboxes/:id/files/download` | 파일 다운로드 |
| POST | `/api/v1/sandboxes/:id/ports` | 포트 노출 |
| GET | `/api/v1/sandboxes/:id/ports` | 노출 포트 목록 |
| DELETE | `/api/v1/sandboxes/:id/ports/:port` | 포트 해제 |
| GET | `/api/v1/sandboxes/:id/usage` | 사용량 조회 |
| GET | `/api/v1/sandboxes/:id/skills` | 스킬 목록 |
| POST | `/api/v1/sandboxes/:id/skills` | 스킬 설치 |
| DELETE | `/api/v1/sandboxes/:id/skills/:name` | 스킬 제거 |

### Conversation API (5)
| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/sandboxes/:id/conversations` | 세션 생성 |
| GET | `/api/v1/sandboxes/:id/conversations` | 세션 목록 |
| POST | `/api/v1/conversations/:id/messages` | 메시지 전송 (→ 자율 실행) |
| GET | `/api/v1/conversations/:id/messages` | 메시지 히스토리 |
| DELETE | `/api/v1/conversations/:id` | 세션 종료 |

### Task & Execution API (4)
| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/tasks/:id` | 태스크 조회 |
| GET | `/api/v1/tasks/:id/logs` | 태스크 로그 |
| POST | `/api/v1/tasks/:id/stop` | 실행 중단 |
| GET | `/api/v1/tasks/:id/steps` | 실행 스텝 조회 |

### Billing API (7)
| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/api-keys` | API 키 등록 (BYOK) |
| GET | `/api/v1/api-keys` | API 키 목록 |
| DELETE | `/api/v1/api-keys/:id` | API 키 삭제 |
| GET | `/api/v1/usage` | 사용량 조회 |
| GET | `/api/v1/usage/limits` | 한도 조회 |
| PUT | `/api/v1/usage/limits` | 한도 설정 |
| GET | `/api/v1/models` | 모델 목록 |

### Skills API (1)
| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/skills` | 사용 가능한 스킬 목록 |

### Admin API (4)
| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/admin/models` | 모델 가격 목록 |
| POST | `/api/v1/admin/models` | 모델 추가 |
| PUT | `/api/v1/admin/models/:id` | 가격 수정 |
| DELETE | `/api/v1/admin/models/:id` | 모델 비활성화 |

### Internal Callback API (2)
| Method | Path | Description |
|--------|------|-------------|
| POST | `/internal/steps` | agent-worker → 스텝 보고 |
| POST | `/internal/complete` | agent-worker → 완료 보고 |

---

## 6. Technology Stack

### Backend (Go)

| Technology | Purpose |
|-----------|---------|
| Go 1.25.0 | Primary language |
| Fiber v2 | HTTP framework (BodyLimit: 16MB) |
| PostgreSQL 15+ | Database |
| k8s.io/client-go | K8s client |
| swaggo/swag | Swagger generation |

### Agent Worker (Python)

| Technology | Purpose |
|-----------|---------|
| Python 3.11+ | Agent runtime |
| FastAPI + uvicorn | HTTP server (sidecar) |
| LangGraph | StateGraph ReAct loop |
| langchain-anthropic | Claude API |
| langchain-openai | OpenAI API |
| httpx | Async HTTP (callbacks) |
| Pydantic v2 | Schema validation |

### Frontend

| Technology | Purpose |
|-----------|---------|
| React 18+ / TypeScript | UI |
| Tailwind CSS | Styling |
| Vite 5 | Build |
| Lucide React | Icons |

### Infrastructure

| Technology | Purpose |
|-----------|---------|
| Kubernetes + Kata Containers | Sandbox isolation (production) |
| OrbStack | Local K8s (dev) |
| Helm 3 | K8s deployment |
| Docker Compose | Local development |

---

## 7. Security

- **Sandbox 격리**: Kata Containers MicroVM (프로덕션), K8s Pod (로컬)
- **API Key 암호화**: AES-256-GCM, key hint만 노출
- **BYOK Only**: 플랫폼 API 키 없음, 사용자 키 필수
- **Pod Security**: Capabilities Drop (NET_RAW, SYS_ADMIN, SYS_PTRACE, MKNOD), sudo 허용 (패키지 설치용)
- **콜백 인증**: CALLBACK_TOKEN 환경변수로 agent-worker ↔ API 인증
- **Auth**: MVP = no auth. Planned = JWT

---

## 8. UI Pages

| Page | Path | Description |
|------|------|-------------|
| Dashboard | `/` | 활성 샌드박스 수, 최근 활동 |
| Agents | `/agents` | 에이전트 갤러리, 샌드박스 생성 |
| Agent Builder | `/agents/new` | 에이전트 커스텀 생성 |
| Sandboxes | `/sandboxes` | 샌드박스 목록 |
| Sandbox Detail | `/sandboxes/:id` | Chat, 실행 Steps, 파일 탐색, 스킬 관리, 사용량 |
| Settings | `/settings` | API 키 관리 (BYOK) |
| Admin | `/admin` | 모델 가격 관리 |

---

## 9. Implementation Status

### ✅ Implemented
- [x] Agent CRUD API + Builder UI + owner_id
- [x] Sandbox management (K8s Pod lifecycle)
- [x] Two-container sidecar pattern (agent-worker + runtime)
- [x] Python ReAct executor (LangGraph StateGraph)
- [x] 10 agent tools (shell, read/write file, search/replace, etc.)
- [x] Conversation system (Chat mode → autonomous execution)
- [x] execution_steps table + real-time step polling
- [x] Context management (compaction, invisible restart, spill-to-file)
- [x] TODO-driven execution (no max_steps limit with active TODOs)
- [x] BYOK API key management (AES-256-GCM)
- [x] Usage tracking (token + cost per sandbox)
- [x] Skills system (PPTX, DOCX, XLSX, PDF)
- [x] File explorer + download
- [x] Admin model pricing
- [x] Swagger/OpenAPI
- [x] Full Web UI (React + TypeScript + Tailwind)
- [x] Helm + OrbStack K8s deployment
- [x] Liveness + Readiness probes
- [x] Async tool execution (non-blocking event loop)

### P1: Custom Agent + Multi-Agent
- [ ] Agent SDK (Python) + Git auto-build pipeline
- [ ] Multi-agent team workflow (LangGraph)
- [ ] Git integration (token management, auto-push)

### P2: Marketplace + Schedule
- [ ] Agent marketplace
- [ ] CronJob scheduled execution
- [ ] Webhook/Slack notifications
