// Agent types
export interface Agent {
  id: string;
  name: string;
  description: string;
  version: string;
  status: 'active' | 'inactive';
  owner_id: string | null;
  spec: AgentSpec;
  created_at: string;
  updated_at: string;
}

export interface AgentSpec {
  llm: {
    provider: string;
    model: string;
  };
  system_prompt: string;
  tools: Tool[];
  runtime: {
    image: string;
    resources: {
      cpu: string;
      memory: string;
    };
  };
}

export interface Tool {
  name: string;
  description: string;
  type?: string;
}

// Sandbox types
export interface Sandbox {
  id: string;
  agent_id: string;
  owner_id: string | null;
  status: 'creating' | 'running' | 'stopped' | 'owned';
  cpu_limit: string;
  memory_limit: string;
  storage_limit: string;
  created_at: string;
  updated_at: string;
}

// Task types
export interface Task {
  id: string;
  sandbox_id: string;
  agent_id: string;
  name: string;
  description: string;
  status: 'pending' | 'running' | 'completed' | 'failed';
  result: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

// Conversation types
export interface ConversationSession {
  id: string;
  sandbox_id: string;
  agent_id: string;
  title: string | null;
  status: 'active' | 'closed';
  model_provider: string;
  model_name: string;
  billing_mode: 'byok' | 'platform';
  created_at: string;
  updated_at: string;
}

export interface ConversationMessage {
  id: string;
  session_id: string;
  task_id?: string;
  role: 'system' | 'user' | 'assistant' | 'tool';
  content: string;
  tool_calls?: ToolCallInfo[];
  token_usage?: {
    input_tokens: number;
    output_tokens: number;
    total_tokens: number;
  };
  cost: number;
  created_at: string;
}

export interface ToolCallInfo {
  id: string;
  name: string;
  arguments: string;
}

// Billing types
export interface UserAPIKey {
  id: string;
  provider: string;
  key_hint: string;
  is_valid: boolean;
  created_at: string;
}

export interface ModelPricing {
  id: string;
  provider: string;
  model_name: string;
  display_name: string;
  input_per_1m_tokens: number;
  output_per_1m_tokens: number;
  is_active: boolean;
}

export interface UsageSummary {
  total_cost: number;
  total_input_tokens: number;
  total_output_tokens: number;
  period_start: string;
  period_end: string;
}

export interface UsageLimit {
  id: string;
  limit_type: 'monthly' | 'daily';
  max_cost?: number;
  max_tokens?: number;
  current_cost: number;
  current_tokens: number;
  period_start: string;
  period_end: string;
}

// Execution types
export interface ExecutionStep {
  id: string;
  task_id: string;
  step_number: number;
  step_type: 'thought' | 'thinking' | 'action' | 'observation' | 'error' | 'finish' | 'interrupted';
  tool_name?: string;
  tool_input?: string;
  tool_output?: string;
  content?: string;
  duration_ms?: number;
  created_at: string;
}

// Skill types
export interface SkillInfo {
  name: string;
  description: string;
  installed: boolean;
  status?: 'installing' | 'installed' | 'failed';
}

// API response types
export interface ListResponse<T> {
  count: number;
  [key: string]: T[] | number;
}

export interface ErrorResponse {
  error: string;
  code: string;
}
