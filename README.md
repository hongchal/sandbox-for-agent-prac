# Agent Sandbox Platform

안전한 샌드박스 환경에서 AI 에이전트를 테스트하고 실행할 수 있는 플랫폼입니다.

## 목차

- [개요](#개요)
- [주요 기능](#주요-기능)
- [아키텍처](#아키텍처)
- [기술 스택](#기술-스택)
- [시작하기](#시작하기)
- [프로젝트 구조](#프로젝트-구조)
- [API 레퍼런스](#api-레퍼런스)
- [설정](#설정)
- [배포](#배포)
- [개발 가이드](#개발-가이드)
- [트러블슈팅](#트러블슈팅)
- [라이선스](#라이선스)
- [기여하기](#기여하기)

## 개요

Agent Sandbox Platform은 AI 에이전트를 Kubernetes 기반의 격리된 환경(Kata Containers)에서 안전하게 실행할 수 있는 플랫폼입니다. 다양한 에이전트 템플릿을 제공하며, 사용자는 원하는 에이전트로 샌드박스를 생성하고, 마음에 들면 해당 샌드박스를 점유하여 자신만의 에이전트로 사용할 수 있습니다.

### 핵심 가치

- **안전성**: Kata Containers + Firecracker를 통한 MicroVM 수준의 격리
- **편의성**: 다양한 에이전트 템플릿 제공으로 빠른 시작
- **확장성**: Kubernetes 기반 아키텍처로 무한 확장 가능
- **소유권**: 테스트 후 마음에 드는 샌드박스를 점유하여 전용 사용

## 주요 기능

### 1. 에이전트 갤러리
- 코드 생성기, 버그 수정자, 코드 리뷰어 등 다양한 에이전트 템플릿
- YAML 기반 에이전트 정의로 쉬운 커스터마이징
- LLM 모델, 시스템 프롬프트, 도구 설정 가능

### 2. 샌드박스 관리
- 원클릭 샌드박스 생성
- 실시간 상태 모니터링
- 샌드박스 점유(Claim) 기능

### 3. 작업 실행
- 샌드박스 내에서 작업 생성 및 실행
- 작업 상태 추적 (pending → running → completed/failed)
- 실행 로그 조회

### 4. 격리된 실행 환경
- Kubernetes + Kata Containers 기반
- 리소스 제한 (CPU, 메모리, 스토리지)
- 네트워크 격리

## 아키텍처

```
┌─────────────────────────────────────────────────────────────────┐
│                         Web UI (React)                          │
└─────────────────────────────┬───────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────┐
│                      API Server (Go/Fiber)                      │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────────────┐ │
│  │  Agent   │  │ Sandbox  │  │   Task   │  │   Agent Runtime  │ │
│  │ Handler  │  │ Handler  │  │ Handler  │  │   (LLM + Tools)  │ │
│  └────┬─────┘  └────┬─────┘  └────┬─────┘  └────────┬─────────┘ │
│       │             │             │                 │           │
│  ┌────▼─────────────▼─────────────▼─────────────────▼─────────┐ │
│  │                    Repository Layer                        │ │
│  │    (AgentRepo, SandboxRepo, TaskRepo)                     │ │
│  └────────────────────────┬──────────────────────────────────┘ │
└───────────────────────────┼─────────────────────────────────────┘
                            │
            ┌───────────────┼───────────────┐
            ▼               ▼               ▼
     ┌──────────┐    ┌──────────┐    ┌──────────────┐
     │ PostgreSQL│    │ K8s API  │    │ LLM Provider │
     │    DB    │    │ (Kata)   │    │  (Claude)    │
     └──────────┘    └──────────┘    └──────────────┘
```

### 컴포넌트 설명

| 컴포넌트 | 역할 |
|---------|------|
| Web UI | React 기반 사용자 인터페이스 |
| API Server | Go/Fiber 기반 RESTful API 서버 |
| Handler | HTTP 요청 처리 및 비즈니스 로직 |
| Repository | 데이터베이스 추상화 계층 |
| K8s Client | Kubernetes API를 통한 샌드박스 관리 |
| Agent Runtime | LLM 호출 및 도구 실행 엔진 |

## 기술 스택

### Backend
- **언어**: Go 1.25+
- **프레임워크**: Fiber v2
- **데이터베이스**: PostgreSQL 15
- **컨테이너**: Kubernetes + Kata Containers

### Frontend
- **프레임워크**: React 18 + TypeScript
- **스타일링**: Tailwind CSS
- **빌드 도구**: Vite 5
- **아이콘**: Lucide React

### Infrastructure
- **컨테이너 오케스트레이션**: Kubernetes
- **패키지 매니저**: Helm 3
- **로컬 개발**: Kind (Kubernetes in Docker)
- **CI/CD**: Docker, Make

## 시작하기

### 사전 요구사항

- Go 1.25 이상
- Node.js 20 이상
- Docker (Docker Desktop 권장)
- kubectl (K8s 배포 시)
- Helm 3 (K8s 배포 시)
- Kind (로컬 K8s 클러스터)

### 빠른 시작 (Docker Compose)

```bash
# 1. 저장소 클론
git clone https://github.com/your-org/agent-sandbox-platform.git
cd agent-sandbox-platform

# 2. 환경 변수 설정
cp .env.example .env
# .env 파일을 편집하여 API 키 설정

# 3. 서비스 시작
docker-compose up -d

# 4. 브라우저에서 접속
open http://localhost:3000
```

### 개발 환경 설정

```bash
# 데이터베이스 시작
make dev-db

# 백엔드 서버 실행
make dev

# 프론트엔드 개발 서버 (별도 터미널)
cd frontend && npm install && npm run dev
```

## 프로젝트 구조

```
agent-sandbox-platform/
├── backend/                      # Go 백엔드 서버
│   ├── cmd/
│   │   └── api-server/          # 메인 엔트리포인트
│   ├── internal/
│   │   ├── agent/               # 에이전트 관련 코드
│   │   │   ├── definition.go    # YAML 파싱
│   │   │   ├── registry.go      # 에이전트 레지스트리
│   │   │   ├── runtime.go       # 실행 엔진
│   │   │   └── tools.go         # 도구 정의
│   │   ├── config/              # 설정 관리
│   │   ├── database/            # DB 연결 및 마이그레이션
│   │   ├── errors/              # 에러 처리
│   │   ├── handler/             # HTTP 핸들러
│   │   ├── logger/              # 로깅
│   │   ├── model/               # 데이터 모델
│   │   ├── repository/          # 데이터 접근 계층
│   │   └── sandbox/             # 샌드박스 관리
│   ├── config/                  # 설정 파일
│   ├── Dockerfile
│   └── go.mod
├── frontend/                    # React 프론트엔드
│   ├── src/
│   │   ├── api/                 # API 클라이언트
│   │   ├── components/          # 공통 컴포넌트
│   │   ├── hooks/               # Custom Hooks
│   │   ├── pages/               # 페이지 컴포넌트
│   │   └── types/               # TypeScript 타입
│   ├── Dockerfile
│   └── package.json
├── helm/                        # Helm Charts
│   └── agent-sandbox/
│       ├── Chart.yaml
│       ├── values.yaml
│       └── templates/
├── agents/                      # 에이전트 템플릿
│   ├── code-generator/
│   └── bug-fixer/
├── docs/                        # 문서
├── docker-compose.yaml          # 로컬 개발용
├── Makefile                     # 빌드 스크립트
└── kind-config.yaml             # Kind 클러스터 설정
```

## API 레퍼런스

### 에이전트 API

#### 에이전트 목록 조회
```http
GET /api/v1/agents
```

**응답**
```json
{
  "agents": [
    {
      "id": "code-generator",
      "name": "Code Generator",
      "description": "An AI agent that generates code based on user requirements",
      "version": "1.0.0",
      "status": "active",
      "spec": {
        "llm": {
          "provider": "anthropic",
          "model": "claude-opus-4-6"
        },
        "system_prompt": "...",
        "tools": [...],
        "runtime": {...}
      },
      "created_at": "2024-01-01T00:00:00Z",
      "updated_at": "2024-01-01T00:00:00Z"
    }
  ],
  "count": 1
}
```

#### 에이전트 상세 조회
```http
GET /api/v1/agents/:id
```

### 샌드박스 API

#### 샌드박스 생성
```http
POST /api/v1/sandboxes
Content-Type: application/json

{
  "agent_id": "code-generator"
}
```

**응답**
```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "agent_id": "code-generator",
  "owner_id": null,
  "status": "creating",
  "created_at": "2024-01-01T00:00:00Z",
  "updated_at": "2024-01-01T00:00:00Z"
}
```

#### 샌드박스 목록 조회
```http
GET /api/v1/sandboxes?owner_id=user123
```

#### 샌드박스 점유
```http
POST /api/v1/sandboxes/:id/claim
Content-Type: application/json

{
  "owner_id": "user123"
}
```

#### 샌드박스 삭제
```http
DELETE /api/v1/sandboxes/:id
```

### 작업 API

#### 작업 생성
```http
POST /api/v1/sandboxes/:id/tasks
Content-Type: application/json

{
  "name": "Generate API",
  "description": "Generate REST API for user management"
}
```

#### 작업 목록 조회
```http
GET /api/v1/sandboxes/:id/tasks
```

#### 작업 로그 조회
```http
GET /api/v1/tasks/:id/logs
```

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
| `ANTHROPIC_API_KEY` | Anthropic API 키 | - |
| `OPENAI_API_KEY` | OpenAI API 키 | - |
| `SANDBOX_NAMESPACE` | 샌드박스 K8s 네임스페이스 | agent-sandbox-workloads |
| `SANDBOX_RUNTIME_CLASS` | K8s RuntimeClass | kata |

### 설정 파일

설정 파일은 `backend/config/config.yaml`에 위치합니다:

```yaml
server:
  port: 8080
  environment: development

sandbox:
  namespace: agent-sandbox-workloads
  runtimeClass: kata
  defaultImage: ghcr.io/agent-sandbox/agent-runtime:latest
  timeout: 3600
  maxConcurrent: 10
  resources:
    cpu: "1"
    memory: "512Mi"
    storage: "1Gi"

agents:
  templatesDir: agents
  defaultProvider: anthropic
  defaultModel: claude-opus-4-6

llm:
  providers:
    - name: anthropic
      models:
        - claude-opus-4-6
        - claude-sonnet-4-6
    - name: openai
      models:
        - gpt-4o
        - gpt-4o-mini

cost:
  defaultLimit: 100.0
  warningThreshold: 0.8

logging:
  level: info
  format: json
```

## 배포

### Kubernetes 배포 (Helm)

```bash
# Kind 클러스터 생성 (로컬)
make k8s-local

# Docker 이미지 빌드
make build-images

# Kind에 이미지 로드
make k8s-load-images

# Helm 배포
make k8s-deploy

# 상태 확인
make k8s-status
```

### values.yaml 주요 설정

```yaml
# API 서버 설정
apiServer:
  replicaCount: 2
  resources:
    limits:
      cpu: "500m"
      memory: "512Mi"

# 샌드박스 설정
sandbox:
  runtimeClass: kata
  maxConcurrent: 20
  resources:
    limits:
      cpu: "1"
      memory: "512Mi"
```

## 개발 가이드

### 새 에이전트 템플릿 추가

1. `agents/` 디렉토리에 새 폴더 생성
2. `agent.yaml` 파일 작성:

```yaml
id: my-agent
name: My Custom Agent
description: Description of my agent
version: "1.0.0"
spec:
  llm:
    provider: anthropic
    model: claude-opus-4-6
  system_prompt: |
    You are a helpful assistant.
  tools:
    - name: read_file
      description: Read a file from the filesystem
      type: filesystem
    - name: write_file
      description: Write content to a file
      type: filesystem
    - name: list_directory
      description: List files in a directory
      type: filesystem
    - name: run_command
      description: Execute a shell command
      type: shell
  runtime:
    image: agent-runtime:latest
    resources:
      cpu: "1"
      memory: "2Gi"
```

3. 서버 재시작 시 자동 로드됨

### 코드 스타일

- **Go**: `gofmt`, `golangci-lint` 사용
- **TypeScript**: ESLint + Prettier 사용
- 커밋 메시지: Conventional Commits 형식

### 테스트

```bash
# 백엔드 테스트
cd backend && go test ./...

# 프론트엔드 테스트
cd frontend && npm test
```

## 트러블슈팅

### 일반적인 문제

#### 데이터베이스 연결 실패
```
Error: failed to connect to database
```
**해결**: `.env` 파일의 DB 설정을 확인하세요.
```bash
# PostgreSQL이 실행 중인지 확인
docker ps | grep postgres

# 로그 확인
docker logs agent-sandbox-postgres
```

#### 샌드박스 생성 실패
```
Error: failed to create sandbox pod
```
**해결**: K8s 클러스터 연결 상태와 권한을 확인하세요.
```bash
# K8s 연결 확인
kubectl cluster-info

# 네임스페이스 확인
kubectl get ns agent-sandbox-workloads
```

#### 프론트엔드 API 연결 실패
```
Network Error: Failed to fetch
```
**해결**: 
1. 백엔드 서버가 실행 중인지 확인
2. Vite 프록시 설정 확인 (`frontend/vite.config.ts`)
3. CORS 설정 확인

#### Kind 클러스터 생성 실패
```
Error: failed to create cluster
```
**해결**: Docker가 실행 중인지 확인하고, 기존 클러스터를 삭제 후 재시도
```bash
kind delete cluster --name agent-sandbox
make k8s-local
```

### 로그 확인

```bash
# 백엔드 로그
docker logs agent-sandbox-api

# K8s 배포 로그
kubectl logs -n agent-sandbox -l app.kubernetes.io/component=api-server

# 샌드박스 Pod 로그
kubectl logs -n agent-sandbox-workloads <pod-name>
```

## 라이선스

MIT License

## 기여하기

1. Fork the repository
2. Create your feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes (`git commit -m 'Add some amazing feature'`)
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request
