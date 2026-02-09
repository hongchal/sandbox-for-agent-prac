# Agent Sandbox Platform - Technical Specification

## 1. Overview

### 1.1 Product Vision

에이전트에게 작업을 맡기면, 격리된 샌드박스에서 자율적으로 수행하고 결과를 제공하는 플랫폼.

### 1.2 플랫폼이 제공하는 3가지

| # | 기능 | 우선순위 | 설명 |
|---|------|---------|------|
| 1 | **범용 에이전트** | P0 | 플랫폼 기본 제공. 사용자가 작업을 지시하면 자율 수행 |
| 2 | **커스텀 에이전트 배포** | P1 | 개발자가 코드로 만든 에이전트를 Git → 자동 빌드 → 샌드박스 실행 |
| 3 | **에이전트 마켓플레이스** | P2 | 오픈소스 에이전트를 셀프호스팅으로 제공 |

### 1.3 Core Value Proposition

- **Safety**: K8s Pods + Kata Containers (MicroVM) 격리. 호스트 접근 불가
- **Autonomy**: ReAct 루프로 에이전트가 자율적으로 작업 수행
- **BYOK**: 사용자가 자기 API 키를 등록하여 사용. 코드에 `BillingModePlatform` 상수와 SQL 기본값 `'platform'`이 잔존하나 실제 동작은 BYOK 전용 (정리 예정)
- **Observability**: 에이전트 실행 과정을 실시간으로 확인 가능
- **Extensibility**: 커스텀 에이전트 배포 + 마켓플레이스

---

## 2. System Architecture

```mermaid
flowchart TB
    WebUI["Web UI (React + TypeScript)"]

    subgraph api [API Server - Go/Fiber]
        AgentHandler["AgentHandler (CRUD)"]
        SandboxHandler["SandboxHandler"]
        TaskHandler["TaskHandler"]
        ConvHandler["ConversationHandler"]
        BillingHandler["BillingHandler"]
        AdminHandler["AdminHandler"]
    end

    subgraph agent_layer [Agent Layer]
        AgentManager["AgentManager"]
        AgentSession["AgentSession (Chat Mode)"]
        AgentExecutor["AgentExecutor (Execute Mode, P0)"]
        WorkflowGraph["Workflow Graph (P1)"]
    end

    subgraph billing_layer [Billing - BYOK Only]
        TrackedModel["TrackedModel (usage audit)"]
        PricingCache["PricingCache (5min TTL)"]
    end

    subgraph langchain [langchaingo]
        LLMModel["llms.Model (Anthropic/OpenAI)"]
        LCTools["tools.Tool (adapters)"]
    end

    subgraph persistence [Persistence]
        AgentRepo["AgentRepository"]
        ConvRepo["ConversationRepository"]
        BillingRepo["BillingRepository"]
        StepRepo["StepRepository (P0)"]
        PgDB[(PostgreSQL)]
    end

    subgraph sandbox_layer [Sandbox Cluster]
        K8sPod["K8s Pod (Kata)"]
        SandboxTools["SandboxToolSet"]
    end

    WebUI -->|"REST API"| api
    ConvHandler --> AgentManager
    TaskHandler --> AgentManager
    AgentManager --> AgentSession
    AgentManager --> AgentExecutor
    AgentExecutor --> TrackedModel
    AgentSession --> TrackedModel
    TrackedModel --> LLMModel
    AgentExecutor --> SandboxTools
    SandboxTools -->|"ExecInPod"| K8sPod
    AgentManager --> ConvRepo
    AgentManager --> StepRepo
    ConvRepo --> PgDB
    BillingRepo --> PgDB
    StepRepo --> PgDB
    PricingCache --> BillingRepo
```

---

## 3. Core Features

### 3.1 Agent Management

에이전트는 두 가지 출처에서 로드된다:
- **시스템 템플릿**: `agents/` 디렉토리의 YAML 파일 (startup 시 Registry에 로드)
- **사용자 생성**: DB에 저장 (Agent Builder UI 또는 API로 생성)

Agent CRUD API: `POST/GET/PUT/DELETE /api/v1/agents`

Agent 모델에 `owner_id` 필드 포함:
- `owner_id IS NULL` → 시스템 템플릿
- `owner_id = "user-123"` → 사용자 생성 에이전트

### 3.2 Sandbox Lifecycle

Sandboxes are isolated K8s Pods where agents execute.

**Statuses**: `creating` -> `running` -> `stopped` | `owned`

**Sandbox Manager**: Dual-layer (in-memory cache + PostgreSQL + K8s client). K8s unavailable 시 시뮬레이션 모드.

### 3.3 User Interaction Modes

| Mode | 설명 | API |
|------|------|-----|
| **Chat** | 요구사항 명확화, 멀티턴 대화 | `POST /conversations/{id}/messages` |
| **Execute** | 자율 실행 (ReAct 루프) | `POST /sessions/{id}/execute` |
| **Review** | 결과 확인 + 추가 수정 요청 | Chat Mode로 복귀 |

```
[Chat] → 대화 → "진행해" → [Execute] → 완료 → [Review/Chat] → "수정해줘" → [Execute]
```

### 3.4 Conversation System (Implemented)

- Session management: Create, list, close per sandbox
- Model selection: Users choose LLM provider/model per session (BYOK 키 필수)
- Audit logging: Every message permanently stored in PostgreSQL
- Token/cost tracking: Per-message usage displayed in UI

### 3.5 Autonomous Execution (P0, AUTONOMOUS_AGENT_ARCHITECTURE.md 참조)

AgentExecutor가 ReAct 루프로 자율 실행:
1. LLM에게 다음 행동 결정 요청 (`GenerateContent` + tools)
2. 도구 호출 감지 시 Sandbox 안에서 실행 (`SandboxToolSet`)
3. 결과를 LLM에 피드백
4. 완료될 때까지 반복 (최대 50 단계, 30분)
5. 매 단계를 `execution_steps`에 저장 → UI에서 실시간 폴링

### 3.6 Creator-Reviewer-Scorer Workflow (Implemented)

LangGraphGo StateGraph 기반 코드리뷰 워크플로우. `workflow.go`에 구현됨.

---

## 4. Data Models

### 4.1 agents (001_init.sql + 004_agent_owner.sql)

| Column | Type | Description |
|--------|------|-------------|
| id | VARCHAR(36) PK | UUID |
| name | VARCHAR(255) | Display name |
| description | TEXT | Description |
| version | VARCHAR(50) | Default: `1.0.0` |
| status | VARCHAR(50) | `active`, `inactive` |
| owner_id | VARCHAR(255) | NULL = system template, non-null = user-created |
| spec | JSONB | `{llm, system_prompt, tools, runtime}` |
| created_at | TIMESTAMP | |
| updated_at | TIMESTAMP | |

### 4.2 sandboxes (001_init.sql)

| Column | Type | Description |
|--------|------|-------------|
| id | VARCHAR(36) PK | UUID |
| agent_id | VARCHAR(255) | Agent ID |
| owner_id | VARCHAR(255) | NULL = public |
| status | VARCHAR(50) | `creating`, `running`, `stopped`, `owned` |
| created_at/updated_at | TIMESTAMP | |

### 4.3 tasks

**Current columns (001_init.sql):**

| Column | Type | Description |
|--------|------|-------------|
| id | VARCHAR(36) PK | UUID |
| sandbox_id | VARCHAR(36) FK | |
| agent_id | VARCHAR(255) | |
| name | VARCHAR(255) | Task name |
| description | TEXT | |
| status | VARCHAR(50) | `pending`, `running`, `completed`, `failed` |
| result | JSONB | |
| created_at/updated_at | TIMESTAMP | |

**Planned additions (005_execution_steps.sql, P0):**

| Column | Type | Description |
|--------|------|-------------|
| execution_mode | VARCHAR(20) | `manual` or `autonomous` |
| session_id | VARCHAR(36) FK | Links to conversation session |
| status += | `interrupted` | Graceful shutdown status |

### 4.4 conversation_sessions (002_conversations.sql)

| Column | Type | Description |
|--------|------|-------------|
| id | VARCHAR(36) PK | |
| sandbox_id | VARCHAR(36) FK | |
| agent_id | VARCHAR(255) | |
| title | VARCHAR(500) | |
| status | VARCHAR(50) | `active`, `closed` |
| model_provider | VARCHAR(50) | `anthropic`, `openai` |
| model_name | VARCHAR(100) | |
| billing_mode | VARCHAR(20) | Always `byok` |
| created_at/updated_at | TIMESTAMP | |

### 4.5 conversation_messages (002_conversations.sql)

| Column | Type | Description |
|--------|------|-------------|
| id | VARCHAR(36) PK | |
| session_id | VARCHAR(36) FK | |
| role | VARCHAR(20) | `system`, `user`, `assistant`, `tool` |
| content | TEXT | |
| tool_calls | JSONB | |
| token_usage | JSONB | |
| cost | DECIMAL(10,6) | |
| created_at | TIMESTAMP | |

### 4.6 Billing Tables (003_billing.sql)

- **user_api_keys**: BYOK API 키 (AES-256-GCM 암호화 저장)
- **model_pricing**: 모델별 가격표 (admin 관리)
- **usage_records**: 모든 LLM 호출 audit log
- **usage_limits**: 사용량 한도 (월별/일별)

### 4.7 execution_steps (005, P0 planned)

| Column | Type | Description |
|--------|------|-------------|
| id | VARCHAR(36) PK | |
| task_id | VARCHAR(36) FK | |
| step_number | INT | |
| step_type | VARCHAR(20) | `thought`, `action`, `observation`, `error`, `finish`, `interrupted` |
| tool_name | VARCHAR(100) | |
| tool_input/tool_output | TEXT | |
| content | TEXT | |
| duration_ms | INT | |
| created_at | TIMESTAMP | |

---

## 5. API Endpoints

### 5.1 Implemented (32 endpoints)

#### Agents (5)

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/agents` | List all agents (system + user) |
| POST | `/api/v1/agents` | Create agent (user-defined) |
| GET | `/api/v1/agents/:id` | Get agent details |
| PUT | `/api/v1/agents/:id` | Update agent |
| DELETE | `/api/v1/agents/:id` | Delete agent |

#### Sandboxes (5)

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/sandboxes` | Create sandbox |
| GET | `/api/v1/sandboxes` | List sandboxes |
| GET | `/api/v1/sandboxes/:id` | Get sandbox |
| POST | `/api/v1/sandboxes/:id/claim` | Claim ownership |
| DELETE | `/api/v1/sandboxes/:id` | Delete sandbox |

#### Tasks (4)

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/sandboxes/:id/tasks` | Create task |
| GET | `/api/v1/sandboxes/:id/tasks` | List tasks |
| GET | `/api/v1/tasks/:id` | Get task |
| GET | `/api/v1/tasks/:id/logs` | Get task logs |

#### Conversations (5)

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/sandboxes/:id/conversations` | Create session |
| GET | `/api/v1/sandboxes/:id/conversations` | List sessions |
| POST | `/api/v1/conversations/:id/messages` | Send message |
| GET | `/api/v1/conversations/:id/messages` | Get history |
| DELETE | `/api/v1/conversations/:id` | Close session |

#### Billing (7)

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/api-keys` | Register API key (BYOK) |
| GET | `/api/v1/api-keys` | List keys (masked) |
| DELETE | `/api/v1/api-keys/:id` | Delete key |
| GET | `/api/v1/usage` | Usage summary |
| GET | `/api/v1/usage/limits` | Get limits |
| PUT | `/api/v1/usage/limits` | Set limits |
| GET | `/api/v1/models` | List models |

#### Admin (4)

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/admin/models` | List all models |
| POST | `/api/v1/admin/models` | Add model |
| PUT | `/api/v1/admin/models/:id` | Update pricing |
| DELETE | `/api/v1/admin/models/:id` | Disable model |

#### System (2)

| Method | Path | Description |
|--------|------|-------------|
| GET | `/health` | Health check |
| GET | `/swagger/*` | Swagger UI |

### 5.2 Planned (P0)

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/sessions/:id/execute` | Start autonomous execution |
| POST | `/api/v1/tasks/:id/stop` | Stop execution |
| GET | `/api/v1/tasks/:id/steps` | Get execution steps (polling) |

### 5.3 Error Codes

**Implemented**: `NOT_FOUND` (404), `INVALID_INPUT` (400), `INTERNAL_ERROR` (500), `CONFLICT` (409), `UNAUTHORIZED` (401), `API_KEY_REQUIRED` (401), `INVALID_API_KEY` (401), `LLM_ERROR` (502)

**Planned**: `LIMIT_EXCEEDED` (402), `MODEL_NOT_AVAILABLE` (404), `SESSION_CLOSED` (409)

---

## 6. Technology Stack

### Backend (Implemented)

| Technology | Purpose |
|-----------|---------|
| Go 1.25.0 | Primary language |
| Fiber v2 | HTTP framework |
| PostgreSQL 15+ | Database |
| langchaingo v0.1.14 | LLM client |
| langgraphgo v0.8.5 | Workflow engine |
| swaggo/swag | Swagger generation |
| k8s.io/client-go | K8s client |

### Frontend (Implemented)

| Technology | Purpose |
|-----------|---------|
| React 18+ / TypeScript | UI |
| Tailwind CSS | Styling |
| Vite | Build |

### Infrastructure

| Technology | Purpose |
|-----------|---------|
| Kubernetes + Kata Containers | Sandbox isolation |
| OrbStack | Local K8s (dev) |
| Traefik (installed separately) | Ingress (production) |
| Helm | K8s deployment |
| Docker Compose | Local development |

---

## 7. Security

- **Sandbox**: Kata Containers MicroVM isolation, Network policies, Resource limits
- **API Key**: AES-256-GCM encryption, key hint only exposed
- **BYOK Only**: No platform API keys. Users must register their own.
- **Auth**: MVP = no auth. Planned = JWT.

---

## 8. Deployment

### Local Development (Docker Compose)
```bash
make dev              # docker-compose up + backend (PostgreSQL + API)
make dev-frontend     # frontend dev server (별도 터미널)
```

### Local Development (K8s / OrbStack)
```bash
make dev-k8s          # OrbStack K8s: build + secrets + helm deploy
make k8s-port-forward # localhost:3000 (frontend), localhost:8080 (API)
```

---

## 9. UI Pages

| Page | Path | Description |
|------|------|-------------|
| Dashboard | `/` | Active sandboxes, recent activity |
| Agents | `/agents` | Gallery (system + my agents), "새 에이전트 만들기" |
| Agent Builder | `/agents/new` | 프롬프트 + 도구 + 모델 선택 |
| Sandboxes | `/sandboxes` | Sandbox list |
| Sandbox Detail | `/sandboxes/:id` | Tabs: Chat, Tasks, Usage |
| Settings | `/settings` | API key management |
| Admin | `/admin` | Model pricing management |

---

## 10. Implementation Status

### Implemented
- [x] Agent CRUD API + Builder UI + owner_id
- [x] Sandbox management (K8s + simulated)
- [x] Task execution (background goroutine)
- [x] Conversation system (Chat mode)
- [x] BYOK API key management (AES-256-GCM)
- [x] Usage tracking (audit log)
- [x] Admin model pricing
- [x] Swagger/OpenAPI
- [x] Full Web UI (React + TypeScript + Tailwind)
- [x] Helm + OrbStack K8s deployment
- [x] Ingress configuration (Traefik/Nginx)

### P0: Autonomous Agent (Next)
- [ ] ExecInPod (K8s remotecommand)
- [ ] SandboxToolSet (8 tools in sandbox)
- [ ] AgentExecutor (ReAct loop)
- [ ] execution_steps table + API
- [ ] Real-time execution log UI

### P1: Custom Agent + Multi-Agent
- [ ] Agent SDK + Git auto-build pipeline
- [ ] Multi-agent team workflow

### P2: Marketplace + Schedule
- [ ] Agent marketplace
- [ ] CronJob scheduled execution
