import type {
  Agent, Sandbox, Task, ErrorResponse,
  ConversationSession, ConversationMessage,
  UserAPIKey, ModelPricing, UsageSummary, UsageLimit,
  ExecutionStep,
} from '../types';

const API_BASE = import.meta.env.VITE_API_BASE_URL || '/api/v1';
const API_TIMEOUT = Number(import.meta.env.VITE_API_TIMEOUT) || 30000;

export class ApiError extends Error {
  constructor(public code: string, message: string) {
    super(message);
    this.name = 'ApiError';
  }
}

async function request<T>(endpoint: string, options?: RequestInit): Promise<T> {
  const controller = new AbortController();
  const timeoutId = setTimeout(() => controller.abort(), API_TIMEOUT);

  try {
    const response = await fetch(`${API_BASE}${endpoint}`, {
      ...options,
      signal: controller.signal,
      headers: {
        'Content-Type': 'application/json',
        ...options?.headers,
      },
    });

    if (!response.ok) {
      const error: ErrorResponse = await response.json().catch(() => ({
        error: 'An unexpected error occurred',
        code: 'UNKNOWN',
      }));
      throw new ApiError(error.code, error.error);
    }

    if (response.status === 204) {
      return {} as T;
    }

    return response.json();
  } catch (error) {
    if (error instanceof ApiError) {
      throw error;
    }
    if (error instanceof Error) {
      if (error.name === 'AbortError') {
        throw new ApiError('TIMEOUT', '요청 시간이 초과되었습니다.');
      }
      throw new ApiError('NETWORK_ERROR', '네트워크 연결을 확인해주세요.');
    }
    throw new ApiError('UNKNOWN', '알 수 없는 오류가 발생했습니다.');
  } finally {
    clearTimeout(timeoutId);
  }
}

// Agent APIs
export async function getAgents(): Promise<{ agents: Agent[]; count: number }> {
  return request('/agents');
}

export async function getAgent(id: string): Promise<Agent> {
  return request(`/agents/${id}`);
}

export async function createAgent(data: {
  name: string; description: string; system_prompt: string;
  provider: string; model_name: string; tools: { name: string; description: string; type: string }[];
  cpu?: string; memory?: string;
}): Promise<Agent> {
  return request('/agents', { method: 'POST', body: JSON.stringify(data) });
}

export async function updateAgent(id: string, data: Partial<{
  name: string; description: string; system_prompt: string;
  provider: string; model_name: string; tools: { name: string; description: string; type: string }[];
}>): Promise<Agent> {
  return request(`/agents/${id}`, { method: 'PUT', body: JSON.stringify(data) });
}

export async function deleteAgent(id: string): Promise<void> {
  return request(`/agents/${id}`, { method: 'DELETE' });
}

// Sandbox APIs
export async function createSandbox(agentId: string): Promise<Sandbox> {
  return request('/sandboxes', {
    method: 'POST',
    body: JSON.stringify({ agent_id: agentId }),
  });
}

export async function getSandboxes(ownerId?: string): Promise<{ sandboxes: Sandbox[]; count: number }> {
  const query = ownerId ? `?owner_id=${ownerId}` : '';
  return request(`/sandboxes${query}`);
}

export async function getSandbox(id: string): Promise<Sandbox> {
  return request(`/sandboxes/${id}`);
}

export async function claimSandbox(id: string, ownerId: string): Promise<Sandbox> {
  return request(`/sandboxes/${id}/claim`, {
    method: 'POST',
    body: JSON.stringify({ owner_id: ownerId }),
  });
}

export async function deleteSandbox(id: string): Promise<void> {
  return request(`/sandboxes/${id}`, {
    method: 'DELETE',
  });
}

// Task APIs
export async function createTask(sandboxId: string, name: string, description: string): Promise<Task> {
  return request(`/sandboxes/${sandboxId}/tasks`, {
    method: 'POST',
    body: JSON.stringify({ name, description }),
  });
}

export async function getTasks(sandboxId: string): Promise<{ tasks: Task[]; count: number }> {
  return request(`/sandboxes/${sandboxId}/tasks`);
}

export async function getTask(id: string): Promise<Task> {
  return request(`/tasks/${id}`);
}

export async function getTaskLogs(id: string): Promise<{ task_id: string; logs: string }> {
  return request(`/tasks/${id}/logs`);
}

// Conversation APIs
export async function createConversation(sandboxId: string, modelProvider: string, modelName: string): Promise<ConversationSession> {
  return request(`/sandboxes/${sandboxId}/conversations`, {
    method: 'POST',
    body: JSON.stringify({ model_provider: modelProvider, model_name: modelName }),
  });
}

export async function getConversations(sandboxId: string): Promise<{ conversations: ConversationSession[]; count: number }> {
  return request(`/sandboxes/${sandboxId}/conversations`);
}

export async function sendMessage(sessionId: string, content: string): Promise<ConversationMessage> {
  return request(`/conversations/${sessionId}/messages`, {
    method: 'POST',
    body: JSON.stringify({ content }),
  });
}

export async function getMessages(sessionId: string): Promise<{ messages: ConversationMessage[]; count: number }> {
  return request(`/conversations/${sessionId}/messages`);
}

export async function closeConversation(sessionId: string): Promise<void> {
  return request(`/conversations/${sessionId}`, { method: 'DELETE' });
}

// API Key APIs
export async function registerAPIKey(provider: string, apiKey: string): Promise<UserAPIKey> {
  return request('/api-keys', {
    method: 'POST',
    body: JSON.stringify({ provider, api_key: apiKey }),
  });
}

export async function getAPIKeys(): Promise<{ api_keys: UserAPIKey[]; count: number }> {
  return request('/api-keys');
}

export async function deleteAPIKey(id: string): Promise<void> {
  return request(`/api-keys/${id}`, { method: 'DELETE' });
}

// Usage APIs
export async function getUsage(period?: string): Promise<UsageSummary> {
  const query = period ? `?period=${period}` : '';
  return request(`/usage${query}`);
}

export async function getUsageLimits(): Promise<{ limits: UsageLimit[] }> {
  return request('/usage/limits');
}

export async function setUsageLimits(limitType: string, maxCost?: number, maxTokens?: number): Promise<UsageLimit> {
  return request('/usage/limits', {
    method: 'PUT',
    body: JSON.stringify({ limit_type: limitType, max_cost: maxCost, max_tokens: maxTokens }),
  });
}

// Model APIs
export async function getModels(): Promise<{ models: ModelPricing[]; count: number }> {
  return request('/models');
}

// Admin APIs
export async function getAdminModels(): Promise<{ models: ModelPricing[]; count: number }> {
  return request('/admin/models');
}

export async function addModel(data: { provider: string; model_name: string; display_name: string; input_per_1m_tokens: number; output_per_1m_tokens: number }): Promise<ModelPricing> {
  return request('/admin/models', { method: 'POST', body: JSON.stringify(data) });
}

export async function updateModelPricing(id: string, inputPer1M: number, outputPer1M: number): Promise<void> {
  return request(`/admin/models/${id}`, {
    method: 'PUT',
    body: JSON.stringify({ input_per_1m_tokens: inputPer1M, output_per_1m_tokens: outputPer1M }),
  });
}

export async function disableModel(id: string): Promise<void> {
  return request(`/admin/models/${id}`, { method: 'DELETE' });
}

// Execution APIs
export async function executeTask(sessionId: string, task: string): Promise<{ task_id: string; status: string; message: string }> {
  return request(`/sessions/${sessionId}/execute`, {
    method: 'POST',
    body: JSON.stringify({ task }),
  });
}

export async function stopExecution(taskId: string): Promise<void> {
  return request(`/tasks/${taskId}/stop`, { method: 'POST' });
}

export async function getExecutionSteps(taskId: string, afterId?: string): Promise<{ steps: ExecutionStep[]; count: number }> {
  const query = afterId ? `?after=${afterId}` : '';
  return request(`/tasks/${taskId}/steps${query}`);
}

// Health check
export async function healthCheck(): Promise<{ status: string }> {
  return fetch('/health').then(r => r.json());
}
