# Agent Sandbox Platform

격리된 샌드박스 환경에서 AI 에이전트가 자율적으로 작업을 수행하는 플랫폼입니다.

## 목차

- [개요](#개요)
- [주요 기능](#주요-기능)
- [아키텍처](#아키텍처)
- [기술 스택](#기술-스택)
- [시작하기](#시작하기)
- [프로젝트 구조](#프로젝트-구조)
- [에이전트 & 스킬](#에이전트--스킬)
- [설정](#설정)
- [배포](#배포)
- [트러블슈팅](#트러블슈팅)
- [라이선스](#라이선스)

## 개요

Agent Sandbox Platform은 AI 에이전트에게 작업을 맡기면 **Kubernetes 기반 격리 환경(Kata Containers / MicroVM)**에서 **자율적으로 수행하고 결과를 제공**하는 플랫폼입니다.

### 핵심 가치

- **안전성**: Kata Containers + Firecracker MicroVM 격리 (프로덕션), OrbStack K8s (로컬)
- **자율성**: ReAct 루프 기반 에이전트가 TODO 완료까지 자동 실행, 컨텍스트 자동 관리
- **BYOK**: 사용자가 자신의 API 키를 등록하여 사용 (Bring Your Own Key)
- **관측성**: 에이전트 실행 과정을 실시간으로 확인 (thinking → action → observation)
- **확장성**: 스킬 시스템으로 에이전트 능력 확장 (문서 생성, 데이터 분석 등)

## 주요 기능

### 1. 에이전트 갤러리 & 빌더
- **Code Generator**: 범용 코드 생성 에이전트
- **Code Reviewer**: 코드 리뷰 및 품질 분석 에이전트
- **Document Reviewer**: 문서 리뷰 에이전트
- YAML + Markdown 기반 에이전트 정의, UI에서 커스텀 에이전트 생성 가능

### 2. 자율 실행 (Autonomous Execution)
- **ReAct 루프**: LLM이 생각(thinking) → 행동(action) → 관찰(observation) 반복
- **TODO 기반 실행**: TODO가 있으면 max_steps 무시하고 완료까지 실행
- **컨텍스트 자동 관리**: 컨텍스트가 길어지면 자동 압축 & 투명한 재시작 (Invisible Restart)
- **실시간 진행 상황**: 매 스텝을 DB에 저장, UI에서 폴링으로 실시간 확인

### 3. 스킬 시스템 (Agent Skills)
- 파일 기반 지식 패키지: `SKILL.md` + 스크립트
- 런타임 설치: 샌드박스에 스킬 추가/제거 가능
- 내장 스킬: PPTX, DOCX, XLSX, PDF 문서 처리

### 4. 샌드박스 관리
- Kubernetes Pod 기반 격리 환경
- 파일 탐색기 & 파일 다운로드
- 리소스 제한 (CPU, 메모리, 스토리지)
- 사용량 추적 (토큰, 비용)

### 5. 대화 시스템 (Chat)
- 멀티턴 대화로 요구사항 명확화
- LLM 모델 선택 (Anthropic Claude, OpenAI GPT)
- 대화 → "진행해" → 자율 실행 → 결과 확인 → 추가 수정 요청

## 아키텍처

```
┌───────────────────────────────────────────────────────────────────────┐
│                         Web UI (React + TypeScript)                    │
│   Dashboard │ Agents │ Sandboxes │ Chat & Steps │ Settings │ Admin    │
└──────────────────────────────┬────────────────────────────────────────┘
                               │ REST API
┌──────────────────────────────▼────────────────────────────────────────┐
│                      API Server (Go / Fiber)                          │
│  ┌────────────┐ ┌──────────────┐ ┌──────────────┐ ┌───────────────┐  │
│  │  Agent Mgr  │ │ Conversation │ │   Sandbox    │ │   Billing     │  │
│  │ (Sessions)  │ │   Handler    │ │   Handler    │ │   Tracker     │  │
│  └──────┬─────┘ └──────┬───────┘ └──────┬───────┘ └───────────────┘  │
│         │              │                │                             │
│  ┌──────▼──────────────▼────────────────▼─────────────────────────┐   │
│  │            Internal Callback API  (/internal/steps, /complete) │   │
│  └────────────────────────────┬───────────────────────────────────┘   │
│                               │                                       │
│  ┌────────────────────────────▼──────────┐  ┌─────────────────────┐  │
│  │          PostgreSQL (Persistence)      │  │   Skill Loader      │  │
│  │  agents, sandboxes, tasks, sessions,   │  │   (skills/ → Pod)   │  │
│  │  messages, steps, billing, skills      │  └─────────────────────┘  │
│  └────────────────────────────────────────┘                           │
└──────────────────────────────┬────────────────────────────────────────┘
                               │ K8s API (Pod CRUD, Exec)
┌──────────────────────────────▼────────────────────────────────────────┐
│                    Sandbox Pod (K8s + Kata Containers)                 │
│  ┌─────────────────────────┐  ┌────────────────────────────────────┐  │
│  │   agent-worker (sidecar) │  │       runtime (main container)    │  │
│  │   Python / FastAPI       │  │       Ubuntu 22.04 + tools        │  │
│  │                          │  │       Node.js, Python, Git, etc.  │  │
│  │  ┌───────────────────┐   │  │                                    │  │
│  │  │ ReAct Executor     │   │  │       /workspace (shared volume)  │  │
│  │  │ (LangGraph)        │   │  │                                    │  │
│  │  │  ┌─ agent_node ──┐ │   │  └────────────────────────────────────┘  │
│  │  │  │ action_node   │ │   │                                          │
│  │  │  │ observe_node  │ │   │  Shared: /workspace (EmptyDir)           │
│  │  │  │ todo_tracker  │ │   │                                          │
│  │  │  │ ctx_manager   │ │   │                                          │
│  │  │  │ ctx_checkpoint│ │   │                                          │
│  │  │  └───────────────┘ │   │                                          │
│  │  └───────────────────┘   │                                          │
│  │                          │                                          │
│  │  Tools: shell, read_file,│                                          │
│  │  write_file, list_files, │                                          │
│  │  search, git, python_exec│                                          │
│  │  web_browse, search_     │                                          │
│  │  replace, insert_after   │                                          │
│  └─────────────────────────┘                                          │
└───────────────────────────────────────────────────────────────────────┘
```

### 컴포넌트

| 컴포넌트 | 역할 |
|---------|------|
| Web UI | React + TypeScript + Tailwind CSS 기반 SPA |
| API Server | Go/Fiber RESTful API, 세션 관리, 콜백 수신 |
| agent-worker | Python FastAPI 사이드카, LangGraph ReAct 루프 실행 |
| runtime | Ubuntu 22.04 기반 실행 환경 (Node.js, Python, Git 등) |
| PostgreSQL | 에이전트, 샌드박스, 대화, 스텝, 빌링 데이터 영구 저장 |
| Skill Loader | 파일 기반 스킬을 Pod에 설치 (tar over stdin) |

## 기술 스택

### Backend (Go)
- **언어**: Go 1.25+
- **프레임워크**: Fiber v2
- **데이터베이스**: PostgreSQL 15
- **K8s 클라이언트**: client-go
- **Swagger**: swaggo/swag

### Agent Worker (Python)
- **프레임워크**: FastAPI + uvicorn
- **에이전트 엔진**: LangGraph (StateGraph)
- **LLM 클라이언트**: LangChain (Anthropic, OpenAI)
- **도구**: subprocess 기반 shell, 파일 I/O, Git 등

### Frontend
- **프레임워크**: React 18 + TypeScript
- **스타일링**: Tailwind CSS
- **빌드 도구**: Vite 5
- **아이콘**: Lucide React

### Infrastructure
- **컨테이너 오케스트레이션**: Kubernetes
- **샌드박스 격리**: Kata Containers + Firecracker (프로덕션)
- **로컬 개발**: OrbStack K8s / Docker Compose
- **배포**: Helm 3
- **CI/CD**: Docker, Make

## 시작하기

### 사전 요구사항

- Go 1.25+
- Node.js 20+
- Python 3.11+
- Docker (Docker Desktop 또는 OrbStack 권장)
- kubectl
- Helm 3

### 빠른 시작 (Docker Compose)

```bash
# 1. 저장소 클론
git clone https://github.com/your-org/agent-sandbox-platform.git
cd agent-sandbox-platform

# 2. 환경 변수 설정
cp .env.example .env
# .env 파일을 편집하여 DB 설정, ENCRYPTION_KEY 등 설정

# 3. 서비스 시작
docker-compose up -d

# 4. 브라우저에서 접속
open http://localhost:3000
```

### Kubernetes 배포 (OrbStack)

```bash
# 1. Docker 이미지 빌드
make build-images

# 2. K8s 배포 (시크릿 + Helm)
make dev-k8s

# 3. 포트 포워딩
make k8s-port-forward

# 4. 브라우저에서 접속
open http://localhost:3000
```

### 개발 환경 설정

```bash
# 데이터베이스만 시작
make dev-db

# 백엔드 서버 실행
make dev

# 프론트엔드 개발 서버 (별도 터미널)
cd frontend && npm install && npm run dev
```

## 프로젝트 구조

```
agent-sandbox-platform/
├── backend/                          # Go API 서버
│   ├── cmd/api-server/               # 메인 엔트리포인트
│   ├── internal/
│   │   ├── agent/                    # AgentManager, 세션 관리
│   │   ├── billing/                  # 사용량 추적 (TrackedModel, PricingCache)
│   │   ├── config/                   # 환경변수 → Config
│   │   ├── crypto/                   # AES-256-GCM 암호화
│   │   ├── database/                 # DB 연결, 마이그레이션 (001~009)
│   │   ├── errors/                   # 에러 타입 + HTTP 상태 매핑
│   │   ├── handler/                  # HTTP 핸들러 (agent, sandbox, task, conversation, billing, admin, skill, internal)
│   │   ├── model/                    # 도메인 모델 (Agent, Sandbox, Task, etc.)
│   │   ├── repository/              # 데이터 접근 계층
│   │   ├── sandbox/                  # K8s 클라이언트, Pod 관리, AgentClient
│   │   ├── skill/                    # 스킬 로더 (SKILL.md 파싱)
│   │   └── worker/                   # (레거시 Go worker, Python으로 대체됨)
│   ├── docs/                         # Swagger 자동 생성
│   └── Dockerfile
├── agent-worker/                     # Python 에이전트 워커 (사이드카)
│   ├── src/
│   │   ├── main.py                   # FastAPI 엔트리포인트
│   │   ├── handler.py                # HTTP 핸들러 (/chat, /status, /stop, /health)
│   │   ├── executor.py               # ReActExecutor (LangGraph StateGraph)
│   │   ├── callback.py               # 백엔드 콜백 클라이언트
│   │   ├── tools.py                  # 10개 도구 정의
│   │   └── prompts/                  # 시스템 프롬프트 모듈
│   │       ├── system.md             # 핵심 시스템 프롬프트
│   │       ├── tool_guide.md         # 도구 사용 가이드
│   │       ├── step_policy.md        # 단계별 정책
│   │       └── output_format.md      # 출력 형식
│   ├── tests/                        # 통합 테스트
│   └── requirements.txt
├── runtime/                          # 샌드박스 런타임 Docker 이미지
│   ├── Dockerfile                    # agent-runtime (Ubuntu 22.04 + tools)
│   └── Dockerfile.agent-worker       # agent-worker (runtime 기반 + Python deps)
├── frontend/                         # React 웹 UI
│   ├── src/
│   │   ├── api/client.ts             # API 클라이언트 (40+ 엔드포인트)
│   │   ├── pages/                    # 7개 페이지 (Home, Agents, Builder, Sandboxes, Detail, Settings, Admin)
│   │   ├── components/               # Layout, ErrorBoundary
│   │   ├── hooks/                    # useToast
│   │   └── types/                    # TypeScript 인터페이스
│   ├── Dockerfile
│   └── nginx.conf
├── agents/                           # 에이전트 템플릿 (YAML + Markdown)
│   ├── code-generator/               # 코드 생성 에이전트
│   ├── bug-fixer/                    # 코드 리뷰 에이전트
│   └── doc-reviewer/                 # 문서 리뷰 에이전트
├── skills/                           # 에이전트 스킬 (SKILL.md + scripts/)
│   ├── pptx/                         # PowerPoint 생성
│   ├── docx/                         # Word 문서 처리
│   ├── xlsx/                         # Excel 스프레드시트
│   └── pdf/                          # PDF 처리
├── helm/agent-sandbox/               # Helm Chart
├── docs/                             # 기술 문서
│   ├── SPEC.md                       # 기술 명세서
│   ├── AUTONOMOUS_AGENT_ARCHITECTURE.md  # 에이전트 아키텍처 설계
│   ├── CODE_STRUCTURE.md             # 코드 구조
│   └── API.md                        # API 레퍼런스
├── docker-compose.yaml               # 로컬 개발 환경
├── Makefile                          # 빌드/배포 자동화
└── .env.example                      # 환경 변수 템플릿
```

## 에이전트 & 스킬

### 기본 제공 에이전트

| 에이전트 | 설명 | 도구 |
|---------|------|------|
| Code Generator | 범용 코드 생성 | read_file, write_file, list_files, shell |
| Code Reviewer | 코드 품질 리뷰 (점수 0~100) | read_file, list_files, search, shell |
| Document Reviewer | 기술 문서 리뷰 | read_file, search |

### 기본 제공 스킬

| 스킬 | 트리거 키워드 | 기능 |
|------|-------------|------|
| pptx | presentation, slides, .pptx | MD → PPTX 변환, python-pptx |
| docx | document, Word, .docx | Word 문서 생성/편집, PDF 변환 |
| xlsx | spreadsheet, Excel, .xlsx | Excel 생성, 차트, CSV 변환 |
| pdf | PDF, .pdf | PDF 생성/병합/분할/변환 |

### 에이전트 도구 (10개)

| 도구 | 설명 |
|------|------|
| `shell` | 셸 명령어 실행 |
| `read_file` | 파일 읽기 (offset, limit 지원) |
| `write_file` | 파일 쓰기/생성 |
| `list_files` | 디렉토리 목록 |
| `search` | grep 기반 파일 검색 |
| `git` | Git 명령어 실행 |
| `python_exec` | Python 코드 실행 |
| `web_browse` | URL 내용 가져오기 (curl) |
| `search_replace` | 파일 내 텍스트 교체 |
| `insert_after` | 앵커 텍스트 뒤에 삽입 |

## 설정

### 환경 변수

| 변수명 | 설명 | 기본값 |
|-------|------|-------|
| `DB_HOST` | 데이터베이스 호스트 | localhost |
| `DB_PORT` | 데이터베이스 포트 | 5432 |
| `DB_USER` | 데이터베이스 사용자 | postgres |
| `DB_PASSWORD` | 데이터베이스 비밀번호 | - |
| `DB_NAME` | 데이터베이스 이름 | agent_sandbox |
| `PORT` | API 서버 포트 | 8080 |
| `ENCRYPTION_KEY` | API 키 암호화 키 (AES-256) | - |
| `SANDBOX_NAMESPACE` | 샌드박스 K8s 네임스페이스 | agent-sandbox-workloads |
| `SANDBOX_RUNTIME_CLASS` | K8s RuntimeClass | kata |
| `SANDBOX_IMAGE` | 런타임 이미지 | agent-runtime:latest |
| `SANDBOX_WORKER_IMAGE` | 워커 이미지 | agent-worker:latest |

### 리소스 기본값

| 항목 | 기본값 | 설명 |
|------|--------|------|
| CPU 제한 | 2 cores | agent-worker 컨테이너 |
| 메모리 제한 | 1Gi | agent-worker 컨테이너 |
| 스토리지 제한 | 5Gi | /workspace EmptyDir |
| Max Steps | 30 | ReAct 루프 최대 단계 (TODO 있으면 무시) |
| Context Token Limit | 80,000 | 이 이상이면 자동 재시작 |

## 배포

### Docker Compose (로컬 개발)

```bash
docker-compose up -d        # PostgreSQL + API + Frontend
docker-compose logs -f       # 로그 확인
docker-compose down          # 종료
```

### Kubernetes 배포 (Helm)

```bash
# OrbStack K8s 컨텍스트 설정
make k8s-context

# Docker 이미지 빌드
make build-images

# 시크릿 생성 + Helm 배포
make dev-k8s

# 상태 확인
make k8s-status

# 포트 포워딩
make k8s-port-forward

# 삭제
make k8s-delete
```

## 트러블슈팅

### agent-worker가 종료됨 (interrupted)

```bash
# Pod 상태 확인
kubectl describe pod <pod-name> -n agent-sandbox-workloads | tail -30

# 컨테이너 상태 확인 (OOMKill 여부)
kubectl get pod <pod-name> -n agent-sandbox-workloads \
  -o jsonpath='{.status.containerStatuses[*].lastState}'

# agent-worker 로그
kubectl logs <pod-name> -n agent-sandbox-workloads -c agent-worker --tail=50
```

**일반적 원인**: 메모리 부족 (기본 1Gi), Readiness probe 타임아웃

### 데이터베이스 연결 실패

```bash
# PostgreSQL 실행 확인
docker ps | grep postgres

# 환경변수 확인
echo $DATABASE_URL
```

### 샌드박스 생성 실패

```bash
# K8s 연결 확인
kubectl cluster-info

# 네임스페이스 확인
kubectl get ns agent-sandbox-workloads

# 이미지 확인
docker images | grep -E "agent-(worker|runtime)"
```

### 스킬 목록 로드 실패

```bash
# skills/ 디렉토리가 API 서버에 마운트되어 있는지 확인
docker-compose exec api-server ls /app/skills/
```

### Callback 400 에러 (agent-worker → API)

- Fiber `BodyLimit` 기본 16MB. 대용량 tool output 시 확인
- Anthropic `AIMessage.content`가 list 형태일 수 있음 → `_to_str()` 변환 확인

## 라이선스

MIT License
