import { useEffect, useState, useRef } from 'react';
import { useParams, useNavigate } from 'react-router-dom';
import {
  ArrowLeft, CheckCircle, Clock, Key, MessageSquare, Play,
  RefreshCw, Send, Terminal, XCircle, BarChart3,
} from 'lucide-react';
import {
  getSandbox, getTasks, createTask, claimSandbox, getTaskLogs,
  getConversations, createConversation, sendMessage, getMessages, getModels,
  getUsage, executeTask, stopExecution, getExecutionSteps, ApiError,
} from '../api/client';
import { useToast } from '../hooks/useToast';
import type { Sandbox, Task, ConversationSession, ConversationMessage, ModelPricing, UsageSummary, ExecutionStep } from '../types';

type TabId = 'chat' | 'tasks' | 'usage';

const statusColors: Record<string, string> = {
  pending: 'bg-yellow-500/10 text-yellow-400',
  running: 'bg-blue-500/10 text-blue-400',
  completed: 'bg-green-500/10 text-green-400',
  failed: 'bg-red-500/10 text-red-400',
};
const statusIcons: Record<string, React.ReactNode> = {
  pending: <Clock className="w-4 h-4" />,
  running: <RefreshCw className="w-4 h-4 animate-spin" />,
  completed: <CheckCircle className="w-4 h-4" />,
  failed: <XCircle className="w-4 h-4" />,
};

export default function SandboxDetailPage() {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const { addToast } = useToast();

  const [sandbox, setSandbox] = useState<Sandbox | null>(null);
  const [loading, setLoading] = useState(true);
  const [activeTab, setActiveTab] = useState<TabId>('chat');

  useEffect(() => {
    if (id) loadSandbox();
  }, [id]);

  async function loadSandbox() {
    setLoading(true);
    try {
      setSandbox(await getSandbox(id!));
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '샌드박스를 불러올 수 없습니다.');
    } finally {
      setLoading(false);
    }
  }

  async function handleClaim() {
    const ownerId = prompt('소유자 ID를 입력하세요:');
    if (!ownerId) return;
    try {
      setSandbox(await claimSandbox(id!, ownerId));
      addToast('success', '샌드박스를 점유했습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '점유에 실패했습니다.');
    }
  }

  if (loading) return <div className="flex items-center justify-center py-12"><RefreshCw className="w-8 h-8 text-zinc-400 animate-spin" /></div>;
  if (!sandbox) return <div className="text-center py-12"><p className="text-zinc-400">샌드박스를 찾을 수 없습니다.</p></div>;

  const tabs: { id: TabId; label: string; icon: React.ReactNode }[] = [
    { id: 'chat', label: '대화', icon: <MessageSquare className="w-4 h-4" /> },
    { id: 'tasks', label: '작업', icon: <Terminal className="w-4 h-4" /> },
    { id: 'usage', label: '사용량', icon: <BarChart3 className="w-4 h-4" /> },
  ];

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-4">
          <button onClick={() => navigate('/sandboxes')} className="p-2 text-zinc-400 hover:text-white hover:bg-zinc-800 rounded-lg"><ArrowLeft className="w-5 h-5" /></button>
          <div>
            <h1 className="text-2xl font-bold text-white">샌드박스</h1>
            <div className="flex items-center gap-3 mt-1">
              <code className="text-sm text-zinc-400">{sandbox.agent_id}</code>
              <span className="text-sm text-zinc-500 capitalize">· {sandbox.status}</span>
            </div>
          </div>
        </div>
        {!sandbox.owner_id && sandbox.status === 'running' && (
          <button onClick={handleClaim} className="flex items-center gap-2 px-3 py-2 bg-blue-600 hover:bg-blue-700 text-white text-sm rounded-lg"><Key className="w-4 h-4" />점유하기</button>
        )}
      </div>

      {/* Tabs */}
      <div className="flex gap-1 border-b border-zinc-800">
        {tabs.map(tab => (
          <button key={tab.id} onClick={() => setActiveTab(tab.id)}
            className={`flex items-center gap-2 px-4 py-3 text-sm font-medium border-b-2 transition-colors ${activeTab === tab.id ? 'border-blue-500 text-white' : 'border-transparent text-zinc-400 hover:text-white'}`}>
            {tab.icon}{tab.label}
          </button>
        ))}
      </div>

      {/* Tab content */}
      {activeTab === 'chat' && <ChatTab sandboxId={id!} />}
      {activeTab === 'tasks' && <TasksTab sandboxId={id!} />}
      {activeTab === 'usage' && <UsageTab />}
    </div>
  );
}

// ============ Chat Tab ============
function ChatTab({ sandboxId }: { sandboxId: string }) {
  const { addToast } = useToast();
  const messagesEndRef = useRef<HTMLDivElement>(null);
  const [sessions, setSessions] = useState<ConversationSession[]>([]);
  const [activeSession, setActiveSession] = useState<string | null>(null);
  const [messages, setMessages] = useState<ConversationMessage[]>([]);
  const [input, setInput] = useState('');
  const [sending, setSending] = useState(false);
  const [models, setModels] = useState<ModelPricing[]>([]);
  const [selectedProvider, setSelectedProvider] = useState('anthropic');
  const [selectedModel, setSelectedModel] = useState('');
  const [creating, setCreating] = useState(false);
  // Execute mode state
  const [executingTaskId, setExecutingTaskId] = useState<string | null>(null);
  const [execSteps, setExecSteps] = useState<ExecutionStep[]>([]);
  const pollingRef = useRef<ReturnType<typeof setInterval> | null>(null);

  // Poll execution steps when executing
  useEffect(() => {
    if (executingTaskId) {
      pollingRef.current = setInterval(async () => {
        try {
          const lastId = execSteps.length > 0 ? execSteps[execSteps.length - 1].id : undefined;
          const res = await getExecutionSteps(executingTaskId, lastId);
          if (res.steps?.length > 0) {
            setExecSteps(prev => [...prev, ...res.steps]);
          }
          // Check if finished
          const lastStep = res.steps?.[res.steps.length - 1];
          if (lastStep && (lastStep.step_type === 'finish' || lastStep.step_type === 'error' || lastStep.step_type === 'interrupted')) {
            if (pollingRef.current) clearInterval(pollingRef.current);
            setExecutingTaskId(null);
          }
        } catch { /* ignore */ }
      }, 2000);
      return () => { if (pollingRef.current) clearInterval(pollingRef.current); };
    }
  }, [executingTaskId, execSteps.length]);

  useEffect(() => {
    loadSessions();
    loadModels();
  }, [sandboxId]);

  useEffect(() => {
    if (activeSession) loadMessages(activeSession);
  }, [activeSession]);

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages]);

  async function loadModels() {
    try {
      const res = await getModels();
      setModels(res.models || []);
      if (res.models?.length > 0) setSelectedModel(res.models[0].model_name);
    } catch { /* ignore */ }
  }

  async function loadSessions() {
    try {
      const res = await getConversations(sandboxId);
      setSessions(res.conversations || []);
      const active = res.conversations?.find(s => s.status === 'active');
      if (active) setActiveSession(active.id);
    } catch { /* ignore */ }
  }

  async function loadMessages(sessionId: string) {
    try {
      const res = await getMessages(sessionId);
      setMessages(res.messages || []);
    } catch { /* ignore */ }
  }

  async function handleNewSession() {
    if (!selectedModel) { addToast('error', '모델을 선택해주세요.'); return; }
    setCreating(true);
    try {
      const session = await createConversation(sandboxId, selectedProvider, selectedModel);
      setSessions(prev => [session, ...prev]);
      setActiveSession(session.id);
      setMessages([]);
      addToast('success', '새 대화가 시작되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '세션 생성에 실패했습니다.');
    } finally {
      setCreating(false);
    }
  }

  async function handleSend(e: React.FormEvent) {
    e.preventDefault();
    if (!input.trim() || !activeSession) return;
    const userMsg = input;
    setInput('');
    setMessages(prev => [...prev, { id: 'temp-' + Date.now(), session_id: activeSession!, role: 'user', content: userMsg, cost: 0, created_at: new Date().toISOString() }]);

    // Check if user wants autonomous execution
    const execTriggers = ['진행해', '실행해', 'execute', 'go ahead', 'proceed'];
    const isExecRequest = execTriggers.some(t => userMsg.toLowerCase().includes(t));

    if (isExecRequest && messages.length > 0) {
      // Gather context from conversation for task description
      const taskContext = messages.filter(m => m.role === 'user').map(m => m.content).join('\n') + '\n' + userMsg;
      try {
        const res = await executeTask(activeSession!, taskContext);
        setExecutingTaskId(res.task_id);
        setExecSteps([]);
        addToast('success', '자율 실행이 시작되었습니다.');
      } catch (error) {
        addToast('error', error instanceof ApiError ? error.message : '실행 시작에 실패했습니다.');
      }
      return;
    }

    // Normal chat mode
    setSending(true);
    try {
      const response = await sendMessage(activeSession!, userMsg);
      setMessages(prev => [...prev, response]);
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '메시지 전송에 실패했습니다.');
    } finally {
      setSending(false);
    }
  }

  async function handleStopExecution() {
    if (!executingTaskId) return;
    try {
      await stopExecution(executingTaskId);
      if (pollingRef.current) clearInterval(pollingRef.current);
      setExecutingTaskId(null);
      addToast('success', '실행이 중단되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '중단에 실패했습니다.');
    }
  }

  const filteredModels = models.filter(m => m.provider === selectedProvider);

  return (
    <div className="flex gap-4 h-[calc(100vh-280px)] min-h-[500px]">
      {/* Session sidebar */}
      <div className="w-64 flex-shrink-0 bg-zinc-900 border border-zinc-800 rounded-xl overflow-hidden flex flex-col">
        <div className="p-3 border-b border-zinc-800">
          <div className="flex gap-2 mb-2">
            <select value={selectedProvider} onChange={e => { setSelectedProvider(e.target.value); setSelectedModel(''); }}
              className="flex-1 px-2 py-1.5 bg-zinc-800 border border-zinc-700 rounded text-sm text-white">
              <option value="anthropic">Anthropic</option>
              <option value="openai">OpenAI</option>
            </select>
          </div>
          <select value={selectedModel} onChange={e => setSelectedModel(e.target.value)}
            className="w-full px-2 py-1.5 bg-zinc-800 border border-zinc-700 rounded text-sm text-white mb-2">
            {filteredModels.length === 0 && <option value="">모델 없음</option>}
            {filteredModels.map(m => <option key={m.model_name} value={m.model_name}>{m.display_name || m.model_name}</option>)}
          </select>
          <button onClick={handleNewSession} disabled={creating}
            className="w-full px-3 py-2 bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-sm rounded-lg">
            {creating ? '생성 중...' : '+ 새 대화'}
          </button>
        </div>
        <div className="flex-1 overflow-y-auto divide-y divide-zinc-800">
          {sessions.map(s => (
            <button key={s.id} onClick={() => setActiveSession(s.id)}
              className={`w-full text-left px-3 py-3 text-sm transition-colors ${activeSession === s.id ? 'bg-zinc-800 text-white' : 'text-zinc-400 hover:bg-zinc-800/50'}`}>
              <div className="font-medium truncate">{s.model_name}</div>
              <div className="text-xs text-zinc-500 mt-0.5">{new Date(s.created_at).toLocaleString('ko-KR')}</div>
            </button>
          ))}
          {sessions.length === 0 && <div className="p-4 text-center text-zinc-500 text-sm">대화가 없습니다</div>}
        </div>
      </div>

      {/* Chat area */}
      <div className="flex-1 bg-zinc-900 border border-zinc-800 rounded-xl flex flex-col overflow-hidden">
        {!activeSession ? (
          <div className="flex-1 flex items-center justify-center text-zinc-500">
            <div className="text-center">
              <MessageSquare className="w-12 h-12 mx-auto mb-3 opacity-50" />
              <p>새 대화를 시작하세요</p>
              <p className="text-sm mt-1">왼쪽에서 모델을 선택하고 '새 대화'를 클릭하세요</p>
            </div>
          </div>
        ) : (
          <>
            {/* Messages */}
            <div className="flex-1 overflow-y-auto p-4 space-y-4">
              {messages.map((msg, i) => (
                <div key={msg.id || i} className={`flex ${msg.role === 'user' ? 'justify-end' : 'justify-start'}`}>
                  <div className={`max-w-[80%] rounded-2xl px-4 py-3 ${msg.role === 'user' ? 'bg-blue-600 text-white' : 'bg-zinc-800 text-zinc-200'}`}>
                    <p className="whitespace-pre-wrap text-sm">{msg.content}</p>
                    {msg.token_usage && (
                      <p className="text-xs mt-2 opacity-60">
                        {msg.token_usage.total_tokens} tokens · ${msg.cost?.toFixed(4)}
                      </p>
                    )}
                  </div>
                </div>
              ))}
              {sending && (
                <div className="flex justify-start">
                  <div className="bg-zinc-800 rounded-2xl px-4 py-3">
                    <RefreshCw className="w-4 h-4 text-zinc-400 animate-spin" />
                  </div>
                </div>
              )}
              <div ref={messagesEndRef} />
            </div>
            {/* Execution log panel */}
            {(executingTaskId || execSteps.length > 0) && (
              <div className="border-t border-zinc-800 max-h-48 overflow-y-auto bg-zinc-950 p-3">
                <div className="flex items-center justify-between mb-2">
                  <span className="text-xs font-medium text-zinc-400">
                    {executingTaskId ? '실행 중...' : '실행 완료'}
                  </span>
                  {executingTaskId && (
                    <button onClick={handleStopExecution}
                      className="px-2 py-1 bg-red-600 hover:bg-red-700 text-white text-xs rounded">
                      중단
                    </button>
                  )}
                </div>
                <div className="space-y-1">
                  {execSteps.map(step => (
                    <div key={step.id} className="flex items-start gap-2 text-xs">
                      <span className={`font-mono w-16 flex-shrink-0 ${
                        step.step_type === 'action' ? 'text-blue-400' :
                        step.step_type === 'observation' ? 'text-green-400' :
                        step.step_type === 'error' ? 'text-red-400' :
                        step.step_type === 'finish' ? 'text-emerald-400' :
                        'text-zinc-500'
                      }`}>[{step.step_type}]</span>
                      <span className="text-zinc-300 break-all">
                        {step.tool_name && <span className="text-yellow-400">{step.tool_name}: </span>}
                        {step.tool_input || step.tool_output || step.content || ''}
                      </span>
                    </div>
                  ))}
                  {executingTaskId && <div className="flex items-center gap-2 text-xs text-zinc-500"><RefreshCw className="w-3 h-3 animate-spin" /> 처리 중...</div>}
                </div>
              </div>
            )}

            {/* Input */}
            <form onSubmit={handleSend} className="p-3 border-t border-zinc-800">
              <div className="flex gap-2">
                <input value={input} onChange={e => setInput(e.target.value)} placeholder="메시지를 입력하세요..."
                  className="flex-1 px-4 py-2.5 bg-zinc-800 border border-zinc-700 rounded-xl text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500" disabled={sending} />
                <button type="submit" disabled={sending || !input.trim()}
                  className="px-4 py-2.5 bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white rounded-xl">
                  <Send className="w-4 h-4" />
                </button>
              </div>
            </form>
          </>
        )}
      </div>
    </div>
  );
}

// ============ Tasks Tab ============
function TasksTab({ sandboxId }: { sandboxId: string }) {
  const { addToast } = useToast();
  const [tasks, setTasks] = useState<Task[]>([]);
  const [taskName, setTaskName] = useState('');
  const [taskDescription, setTaskDescription] = useState('');
  const [creating, setCreating] = useState(false);
  const [selectedTask, setSelectedTask] = useState<Task | null>(null);
  const [logs, setLogs] = useState('');

  useEffect(() => { loadTasks(); }, [sandboxId]);

  async function loadTasks() {
    try {
      const res = await getTasks(sandboxId);
      setTasks(res.tasks || []);
    } catch { /* ignore */ }
  }

  async function handleCreateTask(e: React.FormEvent) {
    e.preventDefault();
    if (!taskName.trim()) return;
    setCreating(true);
    try {
      const task = await createTask(sandboxId, taskName, taskDescription);
      setTasks(prev => [task, ...prev]);
      setTaskName(''); setTaskDescription('');
      addToast('success', '작업이 생성되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '작업 생성에 실패했습니다.');
    } finally {
      setCreating(false);
    }
  }

  async function handleViewLogs(task: Task) {
    setSelectedTask(task);
    try {
      const response = await getTaskLogs(task.id);
      setLogs(typeof response.logs === 'string' ? response.logs : JSON.stringify(response.logs, null, 2));
    } catch { setLogs('로그를 불러올 수 없습니다.'); }
  }

  return (
    <div className="space-y-6">
      {/* New task form */}
      <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6">
        <h2 className="text-lg font-semibold text-white mb-4">새 작업 생성</h2>
        <form onSubmit={handleCreateTask} className="space-y-4">
          <input type="text" value={taskName} onChange={e => setTaskName(e.target.value)} placeholder="작업 이름"
            className="w-full px-4 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500" />
          <textarea value={taskDescription} onChange={e => setTaskDescription(e.target.value)} placeholder="실행할 명령어..." rows={3}
            className="w-full px-4 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500 resize-none" />
          <button type="submit" disabled={creating || !taskName.trim()}
            className="flex items-center gap-2 px-4 py-2 bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white rounded-lg">
            {creating ? <RefreshCw className="w-4 h-4 animate-spin" /> : <Play className="w-4 h-4" />} 작업 생성
          </button>
        </form>
      </div>

      {/* Tasks list */}
      <div className="bg-zinc-900 border border-zinc-800 rounded-xl overflow-hidden">
        <div className="px-6 py-4 border-b border-zinc-800"><h2 className="text-lg font-semibold text-white">작업 목록</h2></div>
        {tasks.length === 0 ? (
          <div className="px-6 py-8 text-center"><Terminal className="w-8 h-8 text-zinc-600 mx-auto mb-2" /><p className="text-zinc-400">아직 작업이 없습니다</p></div>
        ) : (
          <div className="divide-y divide-zinc-800">
            {tasks.map(task => (
              <div key={task.id} className="px-6 py-4 hover:bg-zinc-800/50 cursor-pointer" onClick={() => handleViewLogs(task)}>
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-3">
                    <span className={`p-1.5 rounded ${statusColors[task.status]}`}>{statusIcons[task.status]}</span>
                    <div><p className="font-medium text-white">{task.name}</p><p className="text-sm text-zinc-400">{task.description || '설명 없음'}</p></div>
                  </div>
                  <span className="text-sm text-zinc-500">{new Date(task.created_at).toLocaleString('ko-KR')}</span>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Logs modal */}
      {selectedTask && (
        <div className="fixed inset-0 bg-black/50 flex items-center justify-center p-4 z-50">
          <div className="bg-zinc-900 border border-zinc-800 rounded-xl w-full max-w-2xl max-h-[80vh] overflow-hidden">
            <div className="px-6 py-4 border-b border-zinc-800 flex items-center justify-between">
              <h3 className="font-semibold text-white">{selectedTask.name} - 로그</h3>
              <button onClick={() => setSelectedTask(null)} className="text-zinc-400 hover:text-white">✕</button>
            </div>
            <pre className="p-6 text-sm text-zinc-300 overflow-auto max-h-96">{logs || '로그 없음'}</pre>
          </div>
        </div>
      )}
    </div>
  );
}

// ============ Usage Tab ============
function UsageTab() {
  const [usage, setUsage] = useState<UsageSummary | null>(null);
  const [period, setPeriod] = useState('monthly');

  useEffect(() => { loadUsage(); }, [period]);

  async function loadUsage() {
    try { setUsage(await getUsage(period)); } catch { /* ignore */ }
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-4">
        <h2 className="text-lg font-semibold text-white">사용량</h2>
        <select value={period} onChange={e => setPeriod(e.target.value)}
          className="px-3 py-1.5 bg-zinc-800 border border-zinc-700 rounded-lg text-sm text-white">
          <option value="monthly">월간</option>
          <option value="daily">일간</option>
        </select>
      </div>
      {usage && (
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-5">
            <p className="text-sm text-zinc-400">총 비용 (추정)</p>
            <p className="text-2xl font-bold text-white mt-1">${usage.total_cost?.toFixed(4)}</p>
          </div>
          <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-5">
            <p className="text-sm text-zinc-400">입력 토큰</p>
            <p className="text-2xl font-bold text-white mt-1">{(usage.total_input_tokens || 0).toLocaleString()}</p>
          </div>
          <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-5">
            <p className="text-sm text-zinc-400">출력 토큰</p>
            <p className="text-2xl font-bold text-white mt-1">{(usage.total_output_tokens || 0).toLocaleString()}</p>
          </div>
        </div>
      )}
      {!usage && <p className="text-zinc-500">사용 기록이 없습니다.</p>}
    </div>
  );
}
