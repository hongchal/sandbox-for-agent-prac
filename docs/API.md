# Agent Sandbox Platform - API Reference

**Base URL**: `http://localhost:8080`
**API Version**: v1
**Prefix**: `/api/v1`
**Content-Type**: `application/json` (all request and response bodies)

## Table of Contents

- [Authentication](#authentication)
- [Error Handling](#error-handling)
- [System](#system)
- [Agents](#agents)
- [Sandboxes](#sandboxes)
- [Sandbox Files](#sandbox-files)
- [Sandbox Ports](#sandbox-ports)
- [Sandbox Skills](#sandbox-skills)
- [Sandbox Usage](#sandbox-usage)
- [Tasks](#tasks)
- [Conversations](#conversations)
- [Billing / API Keys](#billing--api-keys)
- [Skills](#skills)
- [Admin](#admin)
- [Internal Callback](#internal-callback)

---

## Authentication

**MVP**: No authentication required. All endpoints are publicly accessible.

**Planned**: JWT Bearer token authentication.

---

## Error Handling

All error responses use a consistent JSON structure:

```json
{
  "error": "human-readable error message",
  "code": "ERROR_CODE"
}
```

### Error Codes

| Code | HTTP Status | Description |
|------|-------------|-------------|
| `NOT_FOUND` | 404 | Resource not found |
| `INVALID_INPUT` | 400 | Invalid request body or parameters |
| `INTERNAL_ERROR` | 500 | Server error |
| `CONFLICT` | 409 | Resource conflict |
| `UNAUTHORIZED` | 401 | Authentication required |
| `API_KEY_REQUIRED` | 401 | No API key registered for provider |
| `INVALID_API_KEY` | 401 | BYOK key decryption failed |
| `LLM_ERROR` | 502 | LLM provider error |

---

## System

### Health Check

```
GET /health
```

**Response** `200 OK`

```json
{ "status": "ok" }
```

### Swagger UI

```
GET /swagger/*
```

---

## Agents

### List Agents

Returns all agents: system templates (from YAML files) + user-created agents (from DB).

```
GET /api/v1/agents
```

**Response** `200 OK`

```json
{
  "agents": [
    {
      "id": "code-generator",
      "name": "Code Generator",
      "description": "AI agent for general-purpose code generation",
      "version": "1.0.0",
      "status": "active",
      "owner_id": null,
      "spec": {
        "llm": { "provider": "anthropic", "model": "claude-opus-4-6" },
        "system_prompt": "...",
        "tools": [...],
        "runtime": { "image": "agent-runtime:latest", "resources": { "cpu": "1", "memory": "2Gi" } }
      }
    }
  ],
  "count": 3
}
```

### Get Agent

```
GET /api/v1/agents/:id
```

### Create Agent

```
POST /api/v1/agents
```

**Request Body**

```json
{
  "name": "My Agent",
  "description": "Custom agent",
  "system_prompt": "You are a helpful assistant...",
  "provider": "anthropic",
  "model_name": "claude-sonnet-4-20250514",
  "tools": [
    { "name": "shell", "description": "Execute shell commands", "type": "shell" }
  ],
  "cpu": "1",
  "memory": "512Mi"
}
```

### Update Agent

```
PUT /api/v1/agents/:id
```

### Delete Agent

```
DELETE /api/v1/agents/:id
```

**Response** `204 No Content`

---

## Sandboxes

### Create Sandbox

Creates a new sandbox with the specified agent. The sandbox runs as a K8s Pod with two containers (agent-worker + runtime).

```
POST /api/v1/sandboxes
```

**Request Body**

```json
{
  "agent_id": "code-generator"
}
```

**Response** `201 Created`

```json
{
  "id": "uuid",
  "agent_id": "code-generator",
  "owner_id": null,
  "status": "creating"
}
```

### List Sandboxes

```
GET /api/v1/sandboxes
GET /api/v1/sandboxes?owner_id=user-123
```

### Get Sandbox

```
GET /api/v1/sandboxes/:id
```

### Claim Sandbox

```
POST /api/v1/sandboxes/:id/claim
```

**Request Body**

```json
{ "owner_id": "user-123" }
```

### Delete Sandbox

```
DELETE /api/v1/sandboxes/:id
```

**Response** `204 No Content`

---

## Sandbox Files

### List Files

```
GET /api/v1/sandboxes/:id/files?path=/workspace
```

**Query Parameters**

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| path | string | /workspace | Directory path |

**Response** `200 OK`

```json
{
  "files": [
    { "name": "src", "path": "/workspace/src", "is_dir": true, "size": 0 },
    { "name": "package.json", "path": "/workspace/package.json", "is_dir": false, "size": 1234 }
  ]
}
```

### Get File Content

```
GET /api/v1/sandboxes/:id/files/content?path=/workspace/package.json
```

**Response** `200 OK`

```json
{
  "path": "/workspace/package.json",
  "content": "{ ... }",
  "size": 1234
}
```

### Download File

Download a file from the sandbox to local machine.

```
GET /api/v1/sandboxes/:id/files/download?path=/workspace/output.pdf
```

**Response** `200 OK` — Binary file stream with `Content-Disposition: attachment` header.

---

## Sandbox Ports

### Expose Port

```
POST /api/v1/sandboxes/:id/ports
```

**Request Body**

```json
{ "port": 3000 }
```

### List Exposed Ports

```
GET /api/v1/sandboxes/:id/ports
```

### Unexpose Port

```
DELETE /api/v1/sandboxes/:id/ports/:port
```

---

## Sandbox Skills

### List Sandbox Skills

Returns skills installed in this sandbox.

```
GET /api/v1/sandboxes/:id/skills
```

**Response** `200 OK`

```json
{
  "skills": [
    { "name": "pptx", "installed_at": "2026-02-10T10:00:00Z" }
  ]
}
```

### Install Skill

Copies skill files to the sandbox Pod.

```
POST /api/v1/sandboxes/:id/skills
```

**Request Body**

```json
{ "skill_name": "pptx" }
```

### Remove Skill

```
DELETE /api/v1/sandboxes/:id/skills/:name
```

---

## Sandbox Usage

### Get Sandbox Usage

Returns token usage and cost for a specific sandbox.

```
GET /api/v1/sandboxes/:id/usage
```

**Response** `200 OK`

```json
{
  "sandbox_id": "uuid",
  "total_input_tokens": 45000,
  "total_output_tokens": 12000,
  "total_cost": 1.23,
  "records": [...]
}
```

---

## Tasks

### Create Task

```
POST /api/v1/sandboxes/:id/tasks
```

**Request Body**

```json
{
  "name": "Generate React App",
  "description": "npx create-react-app my-app"
}
```

### List Tasks

```
GET /api/v1/sandboxes/:id/tasks
```

### Get Task

```
GET /api/v1/tasks/:id
```

**Task Status Values**

| Status | Description |
|--------|-------------|
| `pending` | 생성됨, 아직 시작하지 않음 |
| `running` | 샌드박스에서 실행 중 |
| `completed` | 성공적으로 완료 |
| `failed` | 실패 (result.error 참조) |
| `interrupted` | 중단됨 (사용자 요청 또는 시스템) |

### Get Task Logs

```
GET /api/v1/tasks/:id/logs
```

### Stop Execution

```
POST /api/v1/tasks/:id/stop
```

### Get Execution Steps

Returns real-time execution step logs for monitoring.

```
GET /api/v1/tasks/:id/steps
```

**Response** `200 OK`

```json
{
  "steps": [
    {
      "id": "uuid",
      "step_number": 1,
      "step_type": "assistant",
      "content": "프로젝트를 초기화하겠습니다.",
      "tool_name": "shell",
      "tool_input": "{\"command\": \"npx create-react-app ...\"}",
      "tool_output": "프로젝트 생성 완료",
      "duration_ms": 5200,
      "created_at": "2026-02-10T10:00:05Z"
    }
  ],
  "task_status": "running",
  "count": 1
}
```

---

## Conversations

### Create Conversation Session

```
POST /api/v1/sandboxes/:id/conversations
```

**Request Body**

```json
{
  "model_provider": "anthropic",
  "model_name": "claude-sonnet-4-20250514"
}
```

**Response** `201 Created`

```json
{
  "id": "uuid",
  "sandbox_id": "uuid",
  "agent_id": "code-generator",
  "status": "active",
  "model_provider": "anthropic",
  "model_name": "claude-sonnet-4-20250514",
  "billing_mode": "byok"
}
```

### List Sessions

```
GET /api/v1/sandboxes/:id/conversations
```

### Send Message

Sends a user message to the agent. The agent-worker runs a ReAct loop and reports results via callbacks.

```
POST /api/v1/conversations/:id/messages
```

**Request Body**

```json
{ "content": "React + Tailwind로 포트폴리오 만들어줘" }
```

**Response** `200 OK`

```json
{
  "id": "uuid",
  "session_id": "uuid",
  "role": "user",
  "content": "React + Tailwind로 포트폴리오 만들어줘",
  "created_at": "2026-02-10T10:00:00Z"
}
```

Note: 에이전트 응답은 비동기로 처리됨. `GET /conversations/:id/messages`를 폴링하여 결과 확인.

### Get Message History

```
GET /api/v1/conversations/:id/messages
```

### Get Session Status

```
GET /api/v1/conversations/:id/status
```

### Get Available Tools

```
GET /api/v1/conversations/:id/tools
```

### Close Session

```
DELETE /api/v1/conversations/:id
```

---

## Billing / API Keys

### Register API Key (BYOK)

```
POST /api/v1/api-keys
```

**Request Body**

```json
{
  "provider": "anthropic",
  "api_key": "sk-ant-api03-..."
}
```

**Response** `201 Created`

```json
{
  "id": "uuid",
  "provider": "anthropic",
  "key_hint": "...api3",
  "is_valid": true
}
```

### List API Keys

```
GET /api/v1/api-keys
```

### Delete API Key

```
DELETE /api/v1/api-keys/:id
```

### Get Usage Summary

```
GET /api/v1/usage?period=monthly
```

### Get Usage Limits

```
GET /api/v1/usage/limits
```

### Set Usage Limits

```
PUT /api/v1/usage/limits
```

**Request Body**

```json
{
  "limit_type": "monthly",
  "max_cost": 50.00,
  "max_tokens": 1000000,
  "sandbox_id": null
}
```

### List Available Models

```
GET /api/v1/models
```

---

## Skills

### List Available Skills

Returns all skills available on the platform (from skills/ directory).

```
GET /api/v1/skills
```

**Response** `200 OK`

```json
{
  "skills": [
    {
      "name": "pptx",
      "description": "Use for .pptx files (create, read, edit). Trigger: deck, slides, presentation, .pptx",
      "trigger": "deck, slides, presentation, .pptx"
    },
    {
      "name": "docx",
      "description": "Use for .docx files (create, read, edit). Trigger: document, Word, report, .docx"
    }
  ],
  "count": 4
}
```

---

## Admin

### List Models with Pricing

```
GET /api/v1/admin/models
```

### Add Model

```
POST /api/v1/admin/models
```

**Request Body**

```json
{
  "provider": "anthropic",
  "model_name": "claude-sonnet-4-20250514",
  "display_name": "Claude Sonnet 4",
  "input_per_1m_tokens": 3.00,
  "output_per_1m_tokens": 15.00
}
```

### Update Model Pricing

```
PUT /api/v1/admin/models/:id
```

### Disable Model

```
DELETE /api/v1/admin/models/:id
```

---

## Internal Callback

These endpoints are called by the agent-worker sidecar to report execution progress. Not for external use.

### Report Step

```
POST /internal/steps
```

**Request Body**

```json
{
  "sandbox_id": "uuid",
  "task_id": "uuid",
  "session_id": "uuid",
  "step_type": "assistant",
  "content": "에이전트 응답 텍스트",
  "tool_name": "shell",
  "tool_input": "{\"command\": \"...\"}",
  "tool_output": "명령어 결과",
  "input_tokens": 1500,
  "output_tokens": 320,
  "model": "claude-sonnet-4-20250514"
}
```

**Response** `201 Created`

### Report Complete

```
POST /internal/complete
```

**Request Body**

```json
{
  "sandbox_id": "uuid",
  "task_id": "uuid",
  "session_id": "uuid",
  "status": "completed",
  "output": "작업이 완료되었습니다.",
  "steps": 15,
  "input_tokens": 45000,
  "output_tokens": 12000,
  "error": null
}
```

**Response** `200 OK`

**Status Values**: `completed`, `failed`, `interrupted`, `max_steps`
