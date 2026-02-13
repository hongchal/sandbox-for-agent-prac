# Agent Sandbox Platform - Code Structure

프로젝트의 코드 구조, 각 파일의 역할, 사용자에게 제공하는 기능을 정리한 문서.

## 1. 전체 구조

```
/
├── agents/              에이전트 템플릿 정의 (YAML + Markdown)
├── agent-worker/        Python 에이전트 워커 (사이드카 컨테이너)
├── backend/             Go API 서버
├── frontend/            React 웹 UI
├── runtime/             샌드박스 런타임 Docker 이미지
├── skills/              에이전트 스킬 (SKILL.md + scripts/)
├── helm/                Kubernetes Helm 차트
├── docs/                기술 문서
├── docker-compose.yaml  로컬 개발 환경
├── Makefile             빌드/배포 자동화
├── .env.example         환경 변수 템플릿
└── README.md            프로젝트 소개 및 설정 가이드
```

## 2. Agent Worker (Python) — `agent-worker/`

에이전트의 "두뇌". Sandbox Pod 안에서 사이드카 컨테이너로 실행. LangGraph ReAct 루프로 LLM 호출 + 도구 실행.

### 2.1 Core

| 파일 | 역할 | 사용자 기능 |
|------|------|-----------|
| `src/main.py` | FastAPI 엔트리포인트, uvicorn 서버, lifespan 관리 | 서버 시작/종료 |
| `src/handler.py` | HTTP 핸들러 (POST /chat, GET /status, POST /stop, GET /health) | 채팅 시작, 상태 확인, 실행 중단 |
| `src/executor.py` | **ReActExecutor**: LangGraph StateGraph, ReAct 루프 핵심 | 에이전트 자율 실행 |
| `src/callback.py` | 백엔드 콜백 클라이언트 (steps, complete 보고) | 실시간 진행 상황 전달 |
| `src/tools.py` | 10개 도구 정의 (shell, read/write file, search/replace 등) | 에이전트가 코드 작성, 명령 실행 |

### 2.2 Prompts

| 파일 | 역할 |
|------|------|
| `src/prompts/__init__.py` | 프롬프트 빌더 (모듈 조합) |
| `src/prompts/system.md` | 핵심 시스템 프롬프트 (역할, 행동 규칙) |
| `src/prompts/tool_guide.md` | 도구 사용 가이드 (sandbox 환경, 대용량 파일 전략) |
| `src/prompts/step_policy.md` | 단계별 정책 (TODO 관리, 에러 처리) |
| `src/prompts/output_format.md` | 출력 형식 규칙 |

### 2.3 ReAct Executor 노드 (StateGraph)

```
init_context → context_manager → agent_node → action_node → observe_node → todo_tracker
                    ↑                                                          │
                    ├──── (active TODOs, continue) ────────────────────────────┘
                    │           │
                    │    context_checkpoint → END (auto-restart)
                    │           │
                    │    turn_summary → finish_node → END
                    │           │
                    └─── turn_summary → max_steps_node → END
```

| 노드 | 역할 |
|------|------|
| `init_context` | 시스템 프롬프트 + 파일 트리 + TODO 주입 |
| `context_manager` | 컨텍스트 압축 (10스텝마다), TODO 리마인더 |
| `agent_node` | LLM 호출 → AIMessage (thinking + tool_calls) |
| `action_node` | 도구 실행 (`await tool.ainvoke()`, 비동기) |
| `observe_node` | 결과 처리, spill-to-file (8,000자 초과) |
| `todo_tracker` | todo.md 변경 감지, 라우팅 결정 |
| `context_checkpoint` | 상태 저장 + 재시작 시그널 (토큰 80K 초과) |
| `turn_summary` | 작업 내역 디스크에 기록 |
| `finish_node` | 정상 완료 보고 |
| `max_steps_node` | max_steps 도달 보고 (TODO 없을 때만) |

### 2.4 도구 (10개)

| 도구 | 설명 |
|------|------|
| `ShellTool` | 셸 명령어 실행 (60초 타임아웃) |
| `ReadFileTool` | 파일 읽기 (offset/limit, 10,000자 제한) |
| `WriteFileTool` | 파일 쓰기/생성 |
| `ListFilesTool` | 디렉토리 목록 |
| `SearchTool` | grep -rn 파일 검색 |
| `GitTool` | Git 명령어 실행 |
| `PythonExecTool` | Python 코드 실행 |
| `WebBrowseTool` | curl URL 가져오기 |
| `SearchReplaceTool` | 파일 내 텍스트 교체 |
| `InsertAfterTool` | 앵커 텍스트 뒤에 삽입 |

## 3. Backend (Go) — `backend/`

### 3.1 진입점

| 파일 | 역할 |
|------|------|
| `cmd/api-server/main.go` | Fiber 서버 초기화, DB 연결, 마이그레이션, 라우트 등록, BodyLimit 16MB |

### 3.2 Agent Layer (`internal/agent/`)

| 파일 | 역할 |
|------|------|
| `manager.go` | **AgentManager**: 세션 관리, SendMessageAsync (agent-worker에 /chat 전송) |
| `definition.go` | YAML 에이전트 정의 로드 |
| `registry.go` | 에이전트 인메모리 레지스트리 |
| `llm.go` | LLM 모델 생성 팩토리 |

### 3.3 Sandbox (`internal/sandbox/`)

| 파일 | 역할 |
|------|------|
| `manager.go` | 샌드박스 생명주기 관리 (K8s/시뮬레이션 모드) |
| `k8s_client.go` | K8s API (Pod CRUD, ExecInPod, 리소스 관리, Liveness/Readiness probe) |
| `agent_client.go` | agent-worker HTTP 클라이언트 (SendChat, GetStatus, Stop) |

### 3.4 Skill (`internal/skill/`)

| 파일 | 역할 |
|------|------|
| `loader.go` | skills/ 디렉토리에서 SKILL.md 파싱, 스킬 목록 제공 |

### 3.5 Billing (`internal/billing/`)

| 파일 | 역할 |
|------|------|
| `tracker.go` | TrackedModel: LLM 호출 래퍼, 토큰/비용 추적 |
| `pricing_cache.go` | 모델 가격 캐시 (5분 TTL) |

### 3.6 Handler (`internal/handler/`)

| 파일 | 엔드포인트 | 설명 |
|------|-----------|------|
| `agent.go` | 5개 | 에이전트 CRUD |
| `sandbox.go` | 15+개 | 샌드박스, 파일, 포트, 사용량, 스킬 |
| `task.go` | 4개 | 작업 생성/조회/로그 |
| `conversation.go` | 5+개 | 대화 세션/메시지, 상태, 도구 목록 |
| `billing.go` | 7개 | API 키, 사용량, 모델 |
| `admin.go` | 4개 | 모델 가격 관리 |
| `skill.go` | 3개 | 스킬 관리 (install/remove/list) |
| `internal.go` | 2개 | agent-worker 콜백 (steps, complete) |

### 3.7 Data Layer

#### Repository (`internal/repository/`)

| 파일 | 테이블 |
|------|--------|
| `agent_repository.go` | agents |
| `sandbox_repository.go` | sandboxes |
| `task_repository.go` | tasks |
| `conversation_repository.go` | conversation_sessions, conversation_messages |
| `billing_repository.go` | user_api_keys, model_pricing, usage_records, usage_limits |
| `step_repository.go` | execution_steps |
| `skill_repository.go` | sandbox_skills |

#### Migrations (`internal/database/migrations/`)

| 파일 | 내용 |
|------|------|
| `001_init.sql` | agents, sandboxes, tasks |
| `002_conversations.sql` | conversation_sessions, conversation_messages |
| `003_billing.sql` | user_api_keys, model_pricing, usage_records, usage_limits |
| `004_agent_owner.sql` | agents.owner_id |
| `005_execution_steps.sql` | execution_steps + tasks 확장 |
| `006_message_task_id.sql` | conversation_messages.task_id |
| `006_session_summary.sql` | conversation_sessions.summary |
| `007_sandbox_resources.sql` | 샌드박스 리소스 |
| `008_usage_sandbox_index.sql` | 인덱스 |
| `009_sandbox_skills.sql` | sandbox_skills |

### 3.8 기타

| 파일 | 역할 |
|------|------|
| `internal/config/config.go` | 환경변수 → Config 구조체 |
| `internal/crypto/aes.go` | AES-256-GCM 암호화 (API 키) |
| `internal/errors/errors.go` | 에러 타입 + HTTP 상태 매핑 |
| `internal/model/models.go` | 도메인 모델 정의 |
| `internal/worker/` | (레거시 Go worker — Python agent-worker로 대체됨) |

---

## 4. Frontend — `frontend/`

### 4.1 페이지

| 파일 | 경로 | 사용자 기능 |
|------|------|-----------|
| `HomePage.tsx` | `/` | 대시보드: 활성 샌드박스 수, 최근 활동 |
| `AgentsPage.tsx` | `/agents` | 에이전트 갤러리, 샌드박스 생성 |
| `AgentBuilderPage.tsx` | `/agents/new` | 에이전트 커스텀 생성 |
| `SandboxesPage.tsx` | `/sandboxes` | 샌드박스 목록 |
| `SandboxDetailPage.tsx` | `/sandboxes/:id` | Chat + 실행 Steps + 파일 탐색 + 스킬 + 사용량 |
| `SettingsPage.tsx` | `/settings` | API 키 관리 (BYOK) |
| `AdminPage.tsx` | `/admin` | 모델 가격 관리 |

### 4.2 공통 모듈

| 파일 | 역할 |
|------|------|
| `api/client.ts` | API 엔드포인트 함수 (40+개) |
| `components/Layout.tsx` | 헤더 + 네비게이션 |
| `components/ErrorBoundary.tsx` | React 에러 바운더리 |
| `hooks/useToast.tsx` | 토스트 알림 |
| `types/index.ts` | TypeScript 인터페이스 |

---

## 5. Runtime Docker Images — `runtime/`

| 파일 | 이미지 | 설명 |
|------|--------|------|
| `Dockerfile` | `agent-runtime:latest` | Ubuntu 22.04 + Node.js 20 + Python 3 + Git + curl + 기본 도구 |
| `Dockerfile.agent-worker` | `agent-worker:latest` | agent-runtime 기반 + Python agent-worker 소스 + 의존성 |

---

## 6. Agent Templates — `agents/`

| 디렉토리 | 에이전트 | 도구 |
|---------|---------|------|
| `code-generator/` | 코드 생성 (v1.0.0) | read_file, write_file, list_files, shell |
| `bug-fixer/` | 코드 리뷰 (v2.0.0) | read_file, list_files, search, shell |
| `doc-reviewer/` | 문서 리뷰 (v1.0.0) | read_file, search |

각 에이전트는 `agent.yaml` (메타데이터, 도구, 리소스) + `prompt.md` (시스템 프롬프트)로 구성.

---

## 7. Skills — `skills/`

| 디렉토리 | 트리거 | 주요 의존성 |
|---------|--------|------------|
| `pptx/` | presentation, slides | pptxgenjs, python-pptx, md_to_pptx.js |
| `docx/` | document, Word | python-docx, markitdown, LibreOffice |
| `xlsx/` | spreadsheet, Excel | openpyxl, markitdown |
| `pdf/` | PDF | PyPDF2, reportlab, markitdown, poppler-utils |

각 스킬은 `SKILL.md` (YAML frontmatter + 사용법) + `scripts/` (변환 스크립트 등)로 구성.

---

## 8. Infrastructure

### 8.1 Helm Chart (`helm/agent-sandbox/`)

| 파일 | 역할 |
|------|------|
| `templates/deployment-api.yaml` | API 서버 Deployment |
| `templates/deployment-frontend.yaml` | 프론트엔드 Deployment |
| `templates/deployment-postgres.yaml` | PostgreSQL Deployment |
| `templates/service-*.yaml` | ClusterIP Services |
| `templates/ingress.yaml` | Ingress (Traefik/Nginx) |
| `templates/rbac.yaml` | ServiceAccount + ClusterRole |
| `templates/namespace.yaml` | 샌드박스 워크로드 Namespace |

### 8.2 Docker Compose

| 서비스 | 이미지 | 포트 |
|--------|--------|------|
| postgres | postgres:15-alpine | 5432 |
| api-server | backend/Dockerfile 빌드 | 8080 |
| frontend | frontend/Dockerfile 빌드 | 3000→80 |

---

## 9. API 라우트 등록 순서 (main.go)

```
/swagger/*                                  Swagger UI
/health                                     헬스 체크

/api/v1/agents                              GET, POST
/api/v1/agents/:id                          GET, PUT, DELETE

/api/v1/sandboxes                           POST, GET
/api/v1/sandboxes/:id                       GET, DELETE
/api/v1/sandboxes/:id/claim                 POST
/api/v1/sandboxes/:id/files                 GET (목록)
/api/v1/sandboxes/:id/files/content         GET (내용)
/api/v1/sandboxes/:id/files/download        GET (다운로드)
/api/v1/sandboxes/:id/ports                 POST, GET
/api/v1/sandboxes/:id/ports/:port           DELETE
/api/v1/sandboxes/:id/usage                 GET
/api/v1/sandboxes/:id/skills                GET, POST
/api/v1/sandboxes/:id/skills/:name          DELETE
/api/v1/sandboxes/:id/terminal              WebSocket
/api/v1/sandboxes/:id/tasks                 POST, GET
/api/v1/sandboxes/:id/conversations         POST, GET

/api/v1/tasks/:id                           GET
/api/v1/tasks/:id/logs                      GET
/api/v1/tasks/:id/stop                      POST
/api/v1/tasks/:id/steps                     GET

/api/v1/conversations/:id/messages          POST, GET
/api/v1/conversations/:id/status            GET
/api/v1/conversations/:id/tools             GET
/api/v1/conversations/:id                   DELETE

/api/v1/sessions/:id/execute                POST

/api/v1/api-keys                            POST, GET
/api/v1/api-keys/:id                        DELETE
/api/v1/usage                               GET
/api/v1/usage/limits                        GET, PUT
/api/v1/models                              GET
/api/v1/skills                              GET

/api/v1/admin/models                        GET, POST
/api/v1/admin/models/:id                    PUT, DELETE

/internal/steps                             POST (agent-worker callback)
/internal/complete                          POST (agent-worker callback)
```
