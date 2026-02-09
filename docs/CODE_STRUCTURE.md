# Agent Sandbox Platform - Code Structure

프로젝트의 코드 구조, 각 파일의 역할, 사용자에게 제공하는 기능을 정리한 문서.

## 1. 전체 구조

```
/
├── agents/              에이전트 템플릿 정의 (YAML)
├── backend/             Go API 서버
├── frontend/            React 웹 UI
├── helm/                Kubernetes Helm 차트
├── docs/                기술 문서
├── docker-compose.yaml  로컬 개발 환경
├── Makefile             빌드/배포 자동화
├── config.yaml          서버/DB 기본 설정
├── kind-config.yaml     Kind 로컬 K8s 클러스터 설정
├── .env.example         환경 변수 템플릿
└── README.md            프로젝트 소개 및 설정 가이드
```

## 2. Backend

### 2.1 진입점

| 파일 | 역할 | 사용자 기능 |
|------|------|-----------|
| `cmd/api-server/main.go` | 서버 초기화, 의존성 주입, 라우트 등록, 마이그레이션 실행 | 서버 시작 시 모든 기능 활성화 |

### 2.2 Agent Engine (`internal/agent/`)

에이전트의 "두뇌"와 "손발"을 담당하는 핵심 패키지.

| 파일 | 역할 | 사용자 기능 |
|------|------|-----------|
| `runtime.go` | `Tool` 인터페이스 정의 | 모든 도구의 기반 계약 |
| `tools.go` | 로컬 도구 구현 (FileRead, FileWrite, Shell, ListFiles, Search, Git, WebBrowse, PythonExec) | 에이전트가 파일/명령어/웹/코드 실행 가능 |
| `sandbox_tools.go` | K8s Pod 내부에서 도구를 실행하는 `SandboxToolSet` | 모든 도구가 격리된 환경에서 안전하게 실행 |
| `tool_adapter.go` | 내부 Tool → langchaingo `tools.Tool` 어댑터 | Chat 모드에서 도구 사용 가능 |
| `executor.go` | **AgentExecutor**: ReAct 루프 (LLM → 도구 호출 → 결과 피드백 → 반복) | **에이전트가 자율적으로 작업 수행** |
| `manager.go` | **AgentManager**: 세션 관리, Chat/Execute 모드 디스패치, ExecuteTask/StopExecution | 대화, 자율 실행, 중단 기능 제공 |
| `llm.go` | LLM 모델 생성 팩토리 (Anthropic/OpenAI, BYOK 전용) | 사용자가 선택한 모델로 에이전트 동작 |
| `workflow.go` | Creator-Reviewer-Scorer 워크플로우 (LangGraphGo) | 코드 품질 자동 검증 (점수 80점 이상까지 반복) |
| `definition.go` | YAML 파일에서 에이전트 정의 로드 | 시스템 에이전트 템플릿 제공 |
| `registry.go` | 에이전트 인메모리 레지스트리 (Register/Unregister/Get/List) | 에이전트 목록 조회 |

**실행 흐름:**

```
사용자 "진행해" → AgentManager.ExecuteTask()
  → AgentExecutor.Run() (ReAct 루프 시작)
    → LLM.GenerateContent(messages, tools)
    → SandboxToolSet.Call() → K8s ExecInPod
    → 결과를 LLM에 피드백 → 반복
    → 완료 시 결과 반환
```

### 2.3 Sandbox (`internal/sandbox/`)

에이전트가 실행되는 격리 환경 관리.

| 파일 | 역할 | 사용자 기능 |
|------|------|-----------|
| `manager.go` | 샌드박스 생명주기 관리 (생성/삭제/상태/명령 실행), K8s/시뮬레이션 모드 | 샌드박스 생성, 점유, 삭제 |
| `k8s_client.go` | K8s API 통신 (Pod CRUD, ExecInPod via SPDY, 로그 조회) | 안전한 격리 환경에서 코드 실행 |

### 2.4 Billing (`internal/billing/`)

사용량 추적 (BYOK 전용, 감사 목적).

| 파일 | 역할 | 사용자 기능 |
|------|------|-----------|
| `tracker.go` | `TrackedModel`: LLM 호출 래퍼, 토큰/비용 계산, 비동기 기록, 재시도 | 사용량 투명하게 표시 |
| `pricing_cache.go` | 모델 가격 인메모리 캐시 (5분 TTL) | 빠른 비용 계산 |

### 2.5 Handler (`internal/handler/`)

HTTP API 엔드포인트. 사용자와 직접 상호작용하는 계층.

| 파일 | 엔드포인트 수 | 사용자 기능 |
|------|-------------|-----------|
| `agent.go` | 5개 (CRUD) | 에이전트 만들기/수정/삭제/조회 |
| `sandbox.go` | 5개 | 샌드박스 생성/점유/삭제 |
| `task.go` | 4개 | 작업 생성/조회/로그 확인 |
| `conversation.go` | 5 + 3개 | 대화 세션/메시지 + 자율 실행/중단/진행 상황 |
| `billing.go` | 7개 | API 키 등록/삭제, 사용량 조회, 모델 목록 |
| `admin.go` | 4개 | 모델 가격 관리 (관리자 전용) |
| `swagger_types.go` | - | Swagger 에러 응답 타입 정의 |

### 2.6 Data Layer

#### Database (`internal/database/`)

| 파일 | 역할 | 사용자 기능 |
|------|------|-----------|
| `db.go` | DB 연결 래퍼 (커넥션 풀: max 25, idle 5), Ping, 마이그레이션 실행기 | 서버 시작 시 DB 연결 + 스키마 자동 적용 |

#### Repository (`internal/repository/`)

| 파일 | 테이블 | 사용자 기능 |
|------|--------|-----------|
| `agent_repository.go` | agents | 에이전트 저장/조회 |
| `sandbox_repository.go` | sandboxes | 샌드박스 저장/조회 |
| `task_repository.go` | tasks | 작업 저장/조회 |
| `conversation_repository.go` | conversation_sessions, conversation_messages | 대화 히스토리 영구 저장 |
| `billing_repository.go` | user_api_keys, model_pricing, usage_records, usage_limits | API 키 관리, 사용량 추적 |
| `step_repository.go` | execution_steps | 자율 실행 진행 상황 기록 |

#### Model (`internal/model/`)

| 파일 | 내용 |
|------|------|
| `models.go` | 모든 도메인 모델 정의: Agent, Sandbox, Task, ConversationSession, ConversationMessage, UserAPIKey, ModelPricing, UsageRecord, UsageLimit, ExecutionStep + 상태 enum |

#### Migrations (`internal/database/migrations/`)

| 파일 | 내용 |
|------|------|
| `001_init.sql` | agents, sandboxes, tasks 테이블 + 인덱스 + 트리거 |
| `002_conversations.sql` | conversation_sessions, conversation_messages |
| `003_billing.sql` | user_api_keys, model_pricing, usage_records, usage_limits |
| `004_agent_owner.sql` | agents.owner_id 컬럼 추가 |
| `005_execution_steps.sql` | execution_steps + tasks.execution_mode/session_id |

### 2.7 빌드/설정

| 파일 | 역할 |
|------|------|
| `go.mod` / `go.sum` | Go 모듈 정의, 의존성 목록 (langchaingo, langgraphgo, fiber 등) |
| `config/config.yaml` | 서버/DB/샌드박스 기본 설정값 |
| `Dockerfile` | Go 멀티스테이지 빌드 (golang:1.25-alpine → alpine:3.19) |
| `docs/docs.go` | swaggo 자동 생성 Swagger 등록 코드 (`main.go`에서 blank import) |
| `docs/swagger.json` / `swagger.yaml` | 자동 생성 OpenAPI 스펙 |

### 2.8 기타

| 파일 | 역할 |
|------|------|
| `internal/config/config.go` | 환경변수 → Config 구조체 (DATABASE_URL 또는 개별 DB_* 지원) |
| `internal/crypto/aes.go` | AES-256-GCM 암호화/복호화 (API 키 저장용) |
| `internal/errors/errors.go` | 에러 타입 + HTTP 상태 코드 매핑 |
| `internal/logger/logger.go` | zerolog 기반 로거 |

---

## 3. Frontend

### 3.1 페이지

| 파일 | 경로 | 사용자 기능 |
|------|------|-----------|
| `HomePage.tsx` | `/` | 대시보드: 활성 샌드박스 수, 최근 활동 |
| `AgentsPage.tsx` | `/agents` | 에이전트 갤러리 (시스템/내 에이전트 탭), 샌드박스 생성 |
| `AgentBuilderPage.tsx` | `/agents/new` | 에이전트 만들기 (프롬프트 + 도구 + 모델 + 리소스) |
| `SandboxDetailPage.tsx` | `/sandboxes/:id` | 샌드박스 상세: 대화 탭 (채팅 + 자율 실행 로그), 작업 탭, 사용량 탭 |
| `SandboxesPage.tsx` | `/sandboxes` | 샌드박스 목록, 삭제 |
| `SettingsPage.tsx` | `/settings` | API 키 등록/삭제 (BYOK) |
| `AdminPage.tsx` | `/admin` | 모델 가격 관리 (추가/수정/비활성화) |

### 3.2 공통 모듈

| 파일 | 역할 |
|------|------|
| `api/client.ts` | 모든 API 엔드포인트 함수 (35개), 타임아웃/에러 처리 |
| `components/Layout.tsx` | 헤더 + 네비게이션 (Dashboard, Agents, Sandboxes, Settings, Admin) |
| `components/ErrorBoundary.tsx` | React 에러 바운더리 |
| `hooks/useToast.tsx` | 토스트 알림 (success/error) |
| `types/index.ts` | TypeScript 인터페이스 (Agent, Sandbox, Task, ConversationSession, ConversationMessage, UserAPIKey, ModelPricing, UsageSummary, UsageLimit, ExecutionStep 등) |
| `App.tsx` | React Router 라우트 정의 |
| `main.tsx` | 앱 진입점 |

### 3.3 빌드/설정

| 파일 | 역할 |
|------|------|
| `index.html` | SPA 진입점 HTML |
| `package.json` | Node 의존성, 빌드 스크립트 (dev/build/preview) |
| `vite.config.ts` | Vite 빌드 설정 |
| `tailwind.config.js` | Tailwind CSS 커스텀 설정 |
| `tsconfig.json` | TypeScript 컴파일 옵션 |
| `postcss.config.js` | PostCSS 플러그인 (Tailwind, Autoprefixer) |
| `Dockerfile` | Node 빌드 → Nginx 서빙 |
| `nginx.conf` | SPA 라우팅 + API 프록시 |
| `src/index.css` | 글로벌 스타일 (Tailwind 지시문) |

---

## 4. Infrastructure

### 4.1 Helm Chart (`helm/agent-sandbox/`)

| 파일 | 역할 |
|------|------|
| `Chart.yaml` | 차트 메타데이터 |
| `values.yaml` | 기본 설정값 (이미지, 포트, 리소스, Ingress 등) |
| `templates/_helpers.tpl` | Helm 헬퍼 함수 (이름, 라벨, 셀렉터) |
| `templates/deployment-api.yaml` | API 서버 Deployment (initContainer: wait-for-db) |
| `templates/deployment-frontend.yaml` | 프론트엔드 Deployment |
| `templates/deployment-postgres.yaml` | PostgreSQL Deployment + Service |
| `templates/service-api.yaml` | API ClusterIP Service |
| `templates/service-frontend.yaml` | 프론트엔드 ClusterIP Service |
| `templates/ingress.yaml` | Ingress (Traefik/Nginx, 경로 기반 라우팅) |
| `templates/configmap.yaml` | 에이전트 정의 + 앱 설정 ConfigMap |
| `templates/namespace.yaml` | 샌드박스 워크로드 Namespace |
| `templates/rbac.yaml` | ServiceAccount + ClusterRole + Binding |
| `templates/pvc.yaml` | PostgreSQL 데이터 PersistentVolumeClaim |

### 4.2 Docker

| 파일 | 역할 |
|------|------|
| `backend/Dockerfile` | Go 멀티스테이지 빌드 (golang:1.25-alpine → alpine:3.19) |
| `frontend/Dockerfile` | Node 빌드 → Nginx 서빙 |
| `frontend/nginx.conf` | SPA 라우팅 + API 프록시 (포트포워딩 모드) |

### 4.3 빌드/배포

| 파일 | 역할 |
|------|------|
| `Makefile` | `dev`, `dev-k8s`, `k8s-port-forward`, `build`, `swagger`, `test` 등 |
| `docker-compose.yaml` | 로컬 개발 (PostgreSQL + API + Frontend, `.env`에서 설정 로드) |
| `.env` / `.env.example` | DATABASE_URL, ENCRYPTION_KEY, SANDBOX_* 등 |

---

## 5. Agent Templates (`agents/`)

| 파일 | 에이전트 | 도구 |
|------|---------|------|
| `code-generator/agent.yaml` | 코드 생성 | read_file, write_file, shell |
| `bug-fixer/agent.yaml` | 버그 수정 | read_file, write_file, shell, search |
| `doc-reviewer/agent.yaml` | 문서 리뷰 | read_file, search |

---

## 6. 문서 (`docs/`)

| 파일 | 내용 |
|------|------|
| `SPEC.md` | 기술 명세서 (아키텍처, 데이터 모델, API, 배포) |
| `API.md` | API 레퍼런스 (32개 구현 + 3개 계획 엔드포인트) |
| `AUTONOMOUS_AGENT_ARCHITECTURE.md` | 자율 에이전트 아키텍처 설계 (ReAct 루프, SandboxToolSet, 에러 복구, P0/P1/P2) |
| `CODE_STRUCTURE.md` | 이 문서 |

---

## 7. API 라우트 등록 순서 (main.go)

```
/swagger/*                          Swagger UI
/health                             헬스 체크

/api/v1/agents                      GET (목록), POST (생성)
/api/v1/agents/:id                  GET (조회), PUT (수정), DELETE (삭제)

/api/v1/sandboxes                   POST (생성), GET (목록)
/api/v1/sandboxes/:id               GET (조회), DELETE (삭제)
/api/v1/sandboxes/:id/claim         POST (점유)
/api/v1/sandboxes/:id/tasks         POST (작업 생성), GET (작업 목록)
/api/v1/sandboxes/:id/conversations POST (세션 생성), GET (세션 목록)

/api/v1/tasks/:id                   GET (조회)
/api/v1/tasks/:id/logs              GET (로그)
/api/v1/tasks/:id/stop              POST (실행 중단)
/api/v1/tasks/:id/steps             GET (실행 단계, 폴링)

/api/v1/conversations/:id/messages  POST (메시지 전송), GET (히스토리)
/api/v1/conversations/:id           DELETE (세션 종료)

/api/v1/sessions/:id/execute        POST (자율 실행 시작)

/api/v1/api-keys                    POST (등록), GET (목록)
/api/v1/api-keys/:id                DELETE (삭제)
/api/v1/usage                       GET (사용량)
/api/v1/usage/limits                GET (한도 조회), PUT (한도 설정)
/api/v1/models                      GET (모델 목록)

/api/v1/admin/models                GET (전체 모델), POST (추가)
/api/v1/admin/models/:id            PUT (가격 수정), DELETE (비활성화)
```
