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
- [Tasks](#tasks)
- [Conversations](#conversations)
- [Autonomous Execution (P0)](#autonomous-execution-p0)
- [Billing / API Keys](#billing--api-keys)
- [Admin](#admin)

---

## Authentication

**MVP**: No authentication required. All endpoints are publicly accessible.

**Planned**: JWT Bearer token authentication.

```
Authorization: Bearer <token>
```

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
| `INTERNAL_ERROR` | 500 | Server error (internal details hidden) |
| `CONFLICT` | 409 | Resource conflict |
| `UNAUTHORIZED` | 401 | Authentication required |
| `API_KEY_REQUIRED` | 401 | No API key registered for provider (BYOK required) |
| `INVALID_API_KEY` | 401 | BYOK key decryption failed |
| `LLM_ERROR` | 502 | LLM provider error |

### Planned Error Codes

| Code | HTTP Status | Description |
|------|-------------|-------------|
| `LIMIT_EXCEEDED` | 402 | Usage limit exceeded |
| `MODEL_NOT_AVAILABLE` | 404 | Model is disabled |
| `SESSION_CLOSED` | 409 | Session is closed |

---

## System

> Note: System endpoints are outside the `/api/v1` prefix and are not included in the Swagger UI.

### Health Check

Check if the server is running.

```
GET /health
```

**Response** `200 OK`

```json
{
  "status": "ok"
}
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
        "llm": {
          "provider": "anthropic",
          "model": "claude-opus-4-6"
        },
        "system_prompt": "You are a code generation assistant...",
        "tools": [
          { "name": "read_file", "description": "Read a file", "type": "filesystem" },
          { "name": "write_file", "description": "Write a file", "type": "filesystem" },
          { "name": "shell", "description": "Execute shell commands", "type": "shell" }
        ],
        "runtime": {
          "image": "agent-runtime:latest",
          "resources": { "cpu": "1", "memory": "2Gi" }
        }
      },
      "created_at": "2025-01-01T00:00:00Z",
      "updated_at": "2025-01-01T00:00:00Z"
    }
  ],
  "count": 1
}
```

### Get Agent

Returns a specific agent by ID (checks registry first, then DB).

```
GET /api/v1/agents/:id
```

**Path Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| id | string | Yes | Agent template ID |

**Response** `200 OK`

```json
{
  "id": "code-generator",
  "name": "Code Generator",
  "description": "AI agent for general-purpose code generation",
  "version": "1.0.0",
  "status": "active",
  "spec": { "..." : "..." },
  "created_at": "2025-01-01T00:00:00Z",
  "updated_at": "2025-01-01T00:00:00Z"
}
```

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing agent ID |
| 404 | `NOT_FOUND` | Agent not found |

### Create Agent

Creates a new user-defined agent.

```
POST /api/v1/agents
```

**Request Body**

```json
{
  "name": "News Analyzer",
  "description": "뉴스를 분석하는 에이전트",
  "system_prompt": "You are a news analysis agent...",
  "provider": "anthropic",
  "model_name": "claude-sonnet-4-20250514",
  "tools": [
    { "name": "shell", "description": "Execute shell commands", "type": "shell" },
    { "name": "web_browse", "description": "Browse web pages", "type": "web" }
  ],
  "cpu": "1",
  "memory": "512Mi"
}
```

**Response** `201 Created` - Returns the created Agent object with `owner_id` set to the current user.

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing name or invalid body |
| 500 | `INTERNAL_ERROR` | Database error |

### Update Agent

Updates an existing agent. Only provided fields are updated.

```
PUT /api/v1/agents/:id
```

**Request Body** (all fields optional)

```json
{
  "name": "Updated Name",
  "description": "Updated description",
  "system_prompt": "Updated prompt...",
  "provider": "openai",
  "model_name": "gpt-4o",
  "tools": [{ "name": "shell", "description": "Execute shell commands", "type": "shell" }]
}
```

**Response** `200 OK` - Returns updated Agent object.

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Invalid request body |
| 404 | `NOT_FOUND` | Agent not found |
| 500 | `INTERNAL_ERROR` | Database error |

### Delete Agent

```
DELETE /api/v1/agents/:id
```

**Response** `204 No Content`

---

## Sandboxes

**Sandbox Status Flow**

| Status | Description |
|--------|-------------|
| `creating` | Sandbox is being provisioned (K8s Pod starting) |
| `running` | Sandbox is active, ready for tasks and conversations |
| `owned` | Sandbox has been claimed by a user |
| `stopped` | Sandbox has been stopped |

Status transitions: `creating` -> `running` -> (`owned` via claim | `stopped`)

### Create Sandbox

Creates a new sandbox with the specified agent template. The sandbox runs as a Kubernetes Pod (or in simulated mode if K8s is unavailable).

```
POST /api/v1/sandboxes
```

**Request Body**

```json
{
  "agent_id": "code-generator"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| agent_id | string | Yes | Agent template ID |

**Response** `201 Created`

```json
{
  "id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "agent_id": "code-generator",
  "owner_id": null,
  "status": "creating",
  "created_at": "2025-01-15T10:30:00Z",
  "updated_at": "2025-01-15T10:30:00Z"
}
```

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing or invalid `agent_id` |
| 500 | `INTERNAL_ERROR` | Failed to create sandbox |

### List Sandboxes

Returns all sandboxes. Optionally filter by owner.

```
GET /api/v1/sandboxes
```

**Query Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| owner_id | string | No | Filter by owner. When provided, returns owned + public sandboxes |

**Response** `200 OK`

```json
{
  "sandboxes": [
    {
      "id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
      "agent_id": "code-generator",
      "owner_id": null,
      "status": "running",
      "created_at": "2025-01-15T10:30:00Z",
      "updated_at": "2025-01-15T10:30:05Z"
    }
  ],
  "count": 1
}
```

### Get Sandbox

Returns a specific sandbox by ID.

```
GET /api/v1/sandboxes/:id
```

**Path Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| id | string | Yes | Sandbox UUID |

**Response** `200 OK`

```json
{
  "id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "agent_id": "code-generator",
  "owner_id": null,
  "status": "running",
  "created_at": "2025-01-15T10:30:00Z",
  "updated_at": "2025-01-15T10:30:05Z"
}
```

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing sandbox ID |
| 404 | `NOT_FOUND` | Sandbox not found |

### Claim Sandbox

Marks a sandbox as owned by a user. Once claimed, the sandbox status changes to `owned`.

```
POST /api/v1/sandboxes/:id/claim
```

**Path Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| id | string | Yes | Sandbox UUID |

**Request Body**

```json
{
  "owner_id": "user-123"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| owner_id | string | Yes | User ID to claim ownership |

**Response** `200 OK`

```json
{
  "id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "agent_id": "code-generator",
  "owner_id": "user-123",
  "status": "owned",
  "created_at": "2025-01-15T10:30:00Z",
  "updated_at": "2025-01-15T10:35:00Z"
}
```

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing sandbox ID or owner_id |
| 409 | `CONFLICT` | Sandbox already claimed or invalid state |

### Delete Sandbox

Deletes a sandbox and terminates the associated K8s Pod.

```
DELETE /api/v1/sandboxes/:id
```

**Path Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| id | string | Yes | Sandbox UUID |

**Response** `204 No Content`

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing sandbox ID |
| 404 | `NOT_FOUND` | Sandbox not found |

---

## Tasks

### Create Task

Creates a new task in a sandbox and executes it in the background. The task description is executed as a shell command inside the sandbox (current behavior). Tasks run with a 5-minute timeout.

```
POST /api/v1/sandboxes/:id/tasks
```

**Path Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| id | string | Yes | Sandbox UUID |

**Request Body**

```json
{
  "name": "Generate React App",
  "description": "npx create-react-app my-app --template typescript"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| name | string | Yes | Task name |
| description | string | Recommended | Shell command to execute in the sandbox. Not validated at API level, but empty value will cause execution failure. |

**Response** `201 Created`

```json
{
  "id": "b2c3d4e5-f6a7-8901-bcde-f12345678901",
  "sandbox_id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "agent_id": "code-generator",
  "name": "Generate React App",
  "description": "npx create-react-app my-app --template typescript",
  "status": "pending",
  "result": {},
  "created_at": "2025-01-15T10:31:00Z",
  "updated_at": "2025-01-15T10:31:00Z"
}
```

Note: Task execution begins immediately in a background goroutine with a **5-minute timeout**. Status transitions: `pending` -> `running` -> `completed` or `failed`. Poll `GET /api/v1/tasks/:id` to check status.

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing sandbox ID or task name |
| 404 | `NOT_FOUND` | Sandbox not found |
| 500 | `INTERNAL_ERROR` | Failed to create task |

### List Tasks

Returns all tasks for a sandbox, ordered by creation time (newest first).

```
GET /api/v1/sandboxes/:id/tasks
```

**Path Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| id | string | Yes | Sandbox UUID |

**Response** `200 OK`

```json
{
  "tasks": [
    {
      "id": "b2c3d4e5-f6a7-8901-bcde-f12345678901",
      "sandbox_id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
      "agent_id": "code-generator",
      "name": "Generate React App",
      "description": "npx create-react-app my-app --template typescript",
      "status": "completed",
      "result": {
        "message": "Task completed successfully",
        "output": "Creating a new React app..."
      },
      "created_at": "2025-01-15T10:31:00Z",
      "updated_at": "2025-01-15T10:33:00Z"
    }
  ],
  "count": 1
}
```

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing sandbox ID |
| 404 | `NOT_FOUND` | Sandbox not found |
| 500 | `INTERNAL_ERROR` | Database error |

### Get Task

Returns a specific task by ID.

```
GET /api/v1/tasks/:id
```

**Path Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| id | string | Yes | Task UUID |

**Response** `200 OK`

```json
{
  "id": "b2c3d4e5-f6a7-8901-bcde-f12345678901",
  "sandbox_id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "agent_id": "code-generator",
  "name": "Generate React App",
  "description": "npx create-react-app my-app --template typescript",
  "status": "completed",
  "result": {
    "message": "Task completed successfully",
    "output": "..."
  },
  "created_at": "2025-01-15T10:31:00Z",
  "updated_at": "2025-01-15T10:33:00Z"
}
```

**Task Status Values**

| Status | Description |
|--------|-------------|
| `pending` | Task created, not yet started |
| `running` | Task executing in sandbox |
| `completed` | Task finished successfully |
| `failed` | Task failed (see `result.error`) |

**Task Result Structure**

On success (`status: "completed"`):
```json
{
  "message": "Task completed successfully",
  "output": "command output text..."
}
```

On failure (`status: "failed"`):
```json
{
  "error": "error message describing the failure"
}
```

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing task ID |
| 404 | `NOT_FOUND` | Task not found |
| 500 | `INTERNAL_ERROR` | Database error |

### Get Task Logs

Returns execution logs from the sandbox for a task.

```
GET /api/v1/tasks/:id/logs
```

**Path Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| id | string | Yes | Task UUID |

**Response** `200 OK`

```json
{
  "task_id": "b2c3d4e5-f6a7-8901-bcde-f12345678901",
  "logs": "[INFO] Task started\n[INFO] Processing...\n[INFO] Task completed"
}
```

Note: If sandbox logs are unavailable (e.g., simulated mode), fallback logs are returned instead of an error.

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing task ID |
| 404 | `NOT_FOUND` | Task not found |

---

## Conversations

Multi-turn chat sessions with agents. Each session is bound to a sandbox and a specific LLM model.

### Create Conversation Session

Creates a new conversation session with model selection.

```
POST /api/v1/sandboxes/:id/conversations
```

**Request Body**

```json
{
  "model_provider": "anthropic",
  "model_name": "claude-opus-4-6"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| model_provider | string | Yes | `anthropic` or `openai` |
| model_name | string | Yes | Model identifier |

**Response** `201 Created`

```json
{
  "id": "c3d4e5f6-a7b8-9012-cdef-123456789012",
  "sandbox_id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "agent_id": "code-generator",
  "title": null,
  "status": "active",
  "model_provider": "anthropic",
  "model_name": "claude-opus-4-6",
  "billing_mode": "byok",
  "created_at": "2025-01-15T10:40:00Z",
  "updated_at": "2025-01-15T10:40:00Z"
}
```

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing or invalid provider/model |
| 401 | `API_KEY_REQUIRED` | No API key registered for the provider |
| 401 | `INVALID_API_KEY` | Registered API key decryption failed |
| 500 | `INTERNAL_ERROR` | Failed to create session |

### List Conversation Sessions

```
GET /api/v1/sandboxes/:id/conversations
```

**Response** `200 OK`

```json
{
  "conversations": [
    {
      "id": "c3d4e5f6-a7b8-9012-cdef-123456789012",
      "sandbox_id": "a1b2c3d4-...",
      "agent_id": "code-generator",
      "title": "React project setup",
      "status": "active",
      "model_provider": "anthropic",
      "model_name": "claude-opus-4-6",
      "billing_mode": "byok",
      "created_at": "2025-01-15T10:40:00Z",
      "updated_at": "2025-01-15T10:45:00Z"
    }
  ],
  "count": 1
}
```

### Send Message

Sends a user message and receives the agent's response. The agent may perform tool calls (file read/write, shell commands) within the sandbox.

```
POST /api/v1/conversations/:id/messages
```

**Request Body**

```json
{
  "content": "Create a React TypeScript project with Tailwind CSS"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| content | string | Yes | User message text |

**Response** `200 OK`

```json
{
  "id": "d4e5f6a7-b8c9-0123-def0-234567890123",
  "session_id": "c3d4e5f6-a7b8-9012-cdef-123456789012",
  "role": "assistant",
  "content": "I'll create a React TypeScript project with Tailwind CSS for you...",
  "tool_calls": [
    {
      "id": "tc_001",
      "name": "shell",
      "arguments": "{\"command\": \"npx create-react-app my-app --template typescript\"}"
    }
  ],
  "token_usage": {
    "input_tokens": 150,
    "output_tokens": 320,
    "total_tokens": 470
  },
  "cost": 0.0023,
  "created_at": "2025-01-15T10:41:00Z"
}
```

**Error Responses**

| Status | Code | Condition |
|--------|------|-----------|
| 400 | `INVALID_INPUT` | Missing content |
| 502 | `LLM_ERROR` | LLM provider error |

### Get Message History

Returns all messages for a session (permanent audit log).

```
GET /api/v1/conversations/:id/messages
```

**Response** `200 OK`

```json
{
  "messages": [
    {
      "id": "...",
      "session_id": "...",
      "role": "user",
      "content": "Create a React TypeScript project with Tailwind CSS",
      "tool_calls": null,
      "token_usage": null,
      "cost": 0,
      "created_at": "2025-01-15T10:41:00Z"
    },
    {
      "id": "...",
      "session_id": "...",
      "role": "assistant",
      "content": "I'll create a React TypeScript project...",
      "tool_calls": [...],
      "token_usage": { "input_tokens": 150, "output_tokens": 320, "total_tokens": 470 },
      "cost": 0.0023,
      "created_at": "2025-01-15T10:41:05Z"
    }
  ],
  "count": 2
}
```

### Close Conversation Session

```
DELETE /api/v1/conversations/:id
```

**Response** `204 No Content`

---

## Autonomous Execution (P0)

Planned endpoints for autonomous agent execution.

### Start Execution

Starts autonomous execution of a task. The agent runs in the background using the ReAct loop.

```
POST /api/v1/sessions/:id/execute
```

**Request Body**

```json
{
  "task": "React + Tailwind로 포트폴리오 사이트를 만들어줘"
}
```

**Response** `201 Created`

```json
{
  "task_id": "task-xxx",
  "status": "running",
  "message": "자율 실행이 시작되었습니다."
}
```

### Stop Execution

```
POST /api/v1/tasks/:id/stop
```

**Response** `200 OK`

### Get Execution Steps

Returns execution step logs for real-time monitoring (polling).

```
GET /api/v1/tasks/:id/steps
GET /api/v1/tasks/:id/steps?after=step-id  (incremental)
```

**Response** `200 OK`

```json
{
  "steps": [
    {
      "id": "step-1",
      "step_number": 1,
      "step_type": "action",
      "tool_name": "shell",
      "tool_input": "npx create-react-app portfolio",
      "tool_output": "...",
      "duration_ms": 5200,
      "created_at": "..."
    }
  ],
  "task_status": "running",
  "count": 1
}
```

---

## Billing / API Keys

### Register API Key (BYOK)

Register a user-provided API key for a specific LLM provider. The key is encrypted (AES-256-GCM) before storage.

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

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| provider | string | Yes | `anthropic` or `openai` |
| api_key | string | Yes | API key from provider |

**Response** `201 Created`

```json
{
  "id": "e5f6a7b8-c9d0-1234-ef01-345678901234",
  "provider": "anthropic",
  "key_hint": "...api3",
  "is_valid": true,
  "created_at": "2025-01-15T10:00:00Z"
}
```

Note: The full API key is never returned in any response. Only the last 4 characters (`key_hint`) are exposed.

### List API Keys

```
GET /api/v1/api-keys
```

**Response** `200 OK`

```json
{
  "api_keys": [
    {
      "id": "e5f6a7b8-c9d0-1234-ef01-345678901234",
      "provider": "anthropic",
      "key_hint": "...api3",
      "is_valid": true,
      "created_at": "2025-01-15T10:00:00Z"
    }
  ],
  "count": 1
}
```

### Delete API Key

```
DELETE /api/v1/api-keys/:id
```

**Response** `204 No Content`

### Get Usage Summary

Returns usage statistics for a given period.

```
GET /api/v1/usage
```

**Query Parameters**

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| period | string | No | `monthly` (default) or `daily` |

**Response** `200 OK`

```json
{
  "total_cost": 12.50,
  "total_input_tokens": 500000,
  "total_output_tokens": 250000,
  "period_start": "2025-01-01T00:00:00Z",
  "period_end": "2025-02-01T00:00:00Z"
}
```

### Get Usage Limits

```
GET /api/v1/usage/limits
```

**Response** `200 OK`

```json
{
  "limits": [
    {
      "id": "...",
      "limit_type": "monthly",
      "max_cost": 50.00,
      "max_tokens": null,
      "current_cost": 12.50,
      "current_tokens": 750000,
      "period_start": "2025-01-01T00:00:00Z",
      "period_end": "2025-02-01T00:00:00Z"
    }
  ]
}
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

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| limit_type | string | Yes | `monthly` or `daily` |
| max_cost | number | No | Maximum cost in USD |
| max_tokens | integer | No | Maximum token count |
| sandbox_id | string | No | Scope to specific sandbox (null = global) |

**Response** `200 OK`

### List Available Models

Returns all active models with pricing information.

```
GET /api/v1/models
```

**Response** `200 OK`

```json
{
  "models": [
    {
      "id": "...",
      "provider": "anthropic",
      "model_name": "claude-opus-4-6",
      "display_name": "Claude Opus 4.6",
      "input_per_1m_tokens": 15.00,
      "output_per_1m_tokens": 75.00,
      "is_active": true
    },
    {
      "id": "...",
      "provider": "openai",
      "model_name": "gpt-4o",
      "display_name": "GPT-4o",
      "input_per_1m_tokens": 5.00,
      "output_per_1m_tokens": 15.00,
      "is_active": true
    }
  ],
  "count": 2
}
```

---

## Admin

Admin endpoints for managing model pricing. Access restricted to admin users (via middleware, planned).

### List Models with Pricing

```
GET /api/v1/admin/models
```

**Response** `200 OK` - Same as `GET /api/v1/models` but includes inactive models.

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

**Response** `201 Created`

### Update Model Pricing

```
PUT /api/v1/admin/models/:id
```

**Request Body**

```json
{
  "input_per_1m_tokens": 3.50,
  "output_per_1m_tokens": 17.50
}
```

**Response** `200 OK`

Note: Updating pricing automatically invalidates the in-memory pricing cache.

### Disable Model

```
DELETE /api/v1/admin/models/:id
```

Sets the model's `is_active` flag to `false`. Does not physically delete the record.

**Response** `204 No Content`
