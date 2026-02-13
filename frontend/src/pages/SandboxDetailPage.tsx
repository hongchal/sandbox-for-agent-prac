import { useEffect, useState, useRef, useCallback, lazy, Suspense } from 'react';
import { useParams, useNavigate } from 'react-router-dom';
import {
  ArrowLeft, CheckCircle, Clock, Key, MessageSquare, Play,
  RefreshCw, Send, Square, Terminal as TerminalIcon, XCircle, BarChart3, FolderOpen,
  File, Folder, ChevronRight, Monitor, Loader2, Puzzle, Download, Trash2,
} from 'lucide-react';

const SandboxTerminal = lazy(() => import('../components/Terminal'));
import Markdown from '../components/Markdown';
import ToolStep from '../components/ToolStep';
import {
  getSandbox, getTasks, createTask, claimSandbox, getTaskLogs,
  getConversations, createConversation, sendMessage, getMessages, getModels,
  getUsage, getSandboxUsage, stopExecution, getExecutionSteps, getSessionStatus,
  listFiles, getFileContent, exposePort, unexposePort, listExposedPorts,
  listSandboxSkills, installSkill, removeSkill, downloadFile,
  ApiError,
} from '../api/client';
import type { PortForwardInfo } from '../api/client';
import { useToast } from '../hooks/useToast';
import type { Sandbox, Task, ConversationSession, ConversationMessage, ModelPricing, UsageSummary, ExecutionStep, SkillInfo } from '../types';

type TabId = 'chat' | 'tasks' | 'files' | 'terminal' | 'skills' | 'usage';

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

  // ── Agent polling state: lives in parent so tab switches don't kill it ──
  const [activeTaskId, setActiveTaskId] = useState<string | null>(null);
  const [sending, setSending] = useState(false);
  const [execSteps, setExecSteps] = useState<ExecutionStep[]>([]);
  const [activeSessionForPolling, setActiveSessionForPolling] = useState<string | null>(null);
  const pollingRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const statusPollingRef = useRef<ReturnType<typeof setInterval> | null>(null);

  function stopAllPolling() {
    if (pollingRef.current) { clearInterval(pollingRef.current); pollingRef.current = null; }
    if (statusPollingRef.current) { clearInterval(statusPollingRef.current); statusPollingRef.current = null; }
  }

  // Poll execution steps when we have an active task (runs regardless of active tab)
  useEffect(() => {
    if (activeTaskId) {
      // First: load all existing steps from DB immediately (covers page re-entry)
      (async () => {
        try {
          const res = await getExecutionSteps(activeTaskId);
          if (res.steps?.length > 0) {
            setExecSteps(res.steps);
          }
        } catch { /* ignore */ }
      })();

      let lastSeenId: string | undefined;
      pollingRef.current = setInterval(async () => {
        try {
          const res = await getExecutionSteps(activeTaskId, lastSeenId);
          if (res.steps?.length > 0) {
            if (!lastSeenId) {
              // First poll: replace (already loaded above, but ensure fresh)
              setExecSteps(res.steps);
            } else {
              // Incremental: append new steps only
              setExecSteps(prev => [...prev, ...res.steps]);
            }
            lastSeenId = res.steps[res.steps.length - 1].id;
            const lastStep = res.steps[res.steps.length - 1];
            if (lastStep.step_type === 'finish' || lastStep.step_type === 'error') {
              stopAllPolling();
              setSending(false);
              setActiveTaskId(null);
            }
          }
        } catch { /* ignore */ }
      }, 1500);

      // Also check session status periodically to detect completion
      statusPollingRef.current = setInterval(async () => {
        if (!activeSessionForPolling) return;
        try {
          const status = await getSessionStatus(activeSessionForPolling);
          if (!status.processing) {
            stopAllPolling();
            setSending(false);
            setActiveTaskId(null);
          }
        } catch { /* ignore */ }
      }, 3000);

      return () => stopAllPolling();
    }
  }, [activeTaskId, activeSessionForPolling]);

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
    { id: 'files', label: '파일', icon: <FolderOpen className="w-4 h-4" /> },
    { id: 'terminal', label: '터미널', icon: <Monitor className="w-4 h-4" /> },
    { id: 'tasks', label: '작업', icon: <TerminalIcon className="w-4 h-4" /> },
    { id: 'skills', label: '스킬', icon: <Puzzle className="w-4 h-4" /> },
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
      {activeTab === 'chat' && <ChatTab sandboxId={id!}
        activeTaskId={activeTaskId} setActiveTaskId={setActiveTaskId}
        sending={sending} setSending={setSending}
        execSteps={execSteps} setExecSteps={setExecSteps}
        activeSessionForPolling={activeSessionForPolling} setActiveSessionForPolling={setActiveSessionForPolling}
        stopAllPolling={stopAllPolling}
      />}
      {activeTab === 'files' && <FilesTab sandboxId={id!} />}
      {activeTab === 'terminal' && <TerminalTab sandboxId={id!} />}
      {activeTab === 'tasks' && <TasksTab sandboxId={id!} />}
      {activeTab === 'skills' && <SkillsTab sandboxId={id!} />}
      {activeTab === 'usage' && <UsageTab sandboxId={id!} />}
    </div>
  );
}

// ============ Chat Tab ============
interface ChatTabProps {
  sandboxId: string;
  activeTaskId: string | null;
  setActiveTaskId: (id: string | null) => void;
  sending: boolean;
  setSending: (v: boolean) => void;
  execSteps: ExecutionStep[];
  setExecSteps: (v: ExecutionStep[] | ((prev: ExecutionStep[]) => ExecutionStep[])) => void;
  activeSessionForPolling: string | null;
  setActiveSessionForPolling: (id: string | null) => void;
  stopAllPolling: () => void;
}

function ChatTab({ sandboxId, activeTaskId, setActiveTaskId, sending, setSending, execSteps, setExecSteps, activeSessionForPolling: _, setActiveSessionForPolling, stopAllPolling }: ChatTabProps) {
  const { addToast } = useToast();
  const messagesEndRef = useRef<HTMLDivElement>(null);
  const [sessions, setSessions] = useState<ConversationSession[]>([]);
  const [activeSession, setActiveSession] = useState<string | null>(null);
  const [messages, setMessages] = useState<ConversationMessage[]>([]);
  const [input, setInput] = useState('');
  const [models, setModels] = useState<ModelPricing[]>([]);
  const [selectedProvider, setSelectedProvider] = useState('anthropic');
  const [selectedModel, setSelectedModel] = useState('');
  const [creating, setCreating] = useState(false);

  // 과거 assistant 메시지의 실행 단계를 캐시 (task_id → ExecutionStep[])
  const [historicSteps, setHistoricSteps] = useState<Record<string, ExecutionStep[]>>({});

  // Reload messages when task completes (detected by parent polling clearing activeTaskId)
  const prevTaskIdRef = useRef<string | null>(activeTaskId);
  useEffect(() => {
    if (prevTaskIdRef.current && !activeTaskId && activeSession) {
      // 완료된 task의 execSteps를 historicSteps로 보존
      if (execSteps.length > 0) {
        setHistoricSteps(prev => ({ ...prev, [prevTaskIdRef.current!]: execSteps }));
      }
      // task 완료 후 DB에 저장될 시간을 주고 메시지 리로드
      const timer = setTimeout(async () => {
        await loadMessages(activeSession);
      }, 1500);
      prevTaskIdRef.current = activeTaskId;
      return () => clearTimeout(timer);
    }
    prevTaskIdRef.current = activeTaskId;
  }, [activeTaskId, activeSession]);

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
      if (active) {
        setActiveSession(active.id);
        setActiveSessionForPolling(active.id);
        // Check if this session has an active task running (e.g. after tab switch)
        // Only if parent isn't already tracking a task
        if (!activeTaskId) {
          try {
            const status = await getSessionStatus(active.id);
            if (status.processing && status.task_id) {
              setSending(true);
              setActiveTaskId(status.task_id);
            }
          } catch { /* ignore */ }
        }
      }
    } catch { /* ignore */ }
  }

  async function loadMessages(sessionId: string) {
    try {
      const res = await getMessages(sessionId);
      const msgs = res.messages || [];
      // Smart merge: prevent flickering by not downgrading the message list.
      // If DB has fewer real messages than what we're showing (minus temps), keep current.
      setMessages(prev => {
        const prevReal = prev.filter(m => !m.id.startsWith('temp-'));
        // DB caught up or has more messages: use DB version
        if (msgs.length >= prevReal.length) return msgs;
        // DB hasn't saved the latest assistant message yet — keep existing
        return prev;
      });

      // assistant 메시지에 task_id가 있으면 해당 task의 실행 단계를 가져옵니다.
      const taskIds = msgs
        .filter((m: ConversationMessage) => m.role === 'assistant' && m.task_id)
        .map((m: ConversationMessage) => m.task_id!)
        .filter((tid: string) => !historicSteps[tid]);

      if (taskIds.length > 0) {
        const newSteps: Record<string, ExecutionStep[]> = {};
        await Promise.all(
          taskIds.map(async (tid: string) => {
            try {
              const stepRes = await getExecutionSteps(tid);
              if (stepRes.steps && stepRes.steps.length > 0) {
                newSteps[tid] = stepRes.steps;
              }
            } catch { /* ignore */ }
          })
        );
        if (Object.keys(newSteps).length > 0) {
          setHistoricSteps(prev => ({ ...prev, ...newSteps }));
        }
      }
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

    // 현재 실행 중이던 execSteps를 historicSteps로 보존 (사라지지 않도록)
    if (execSteps.length > 0 && activeTaskId) {
      setHistoricSteps(prev => ({ ...prev, [activeTaskId]: execSteps }));
    }

    // 모든 메시지는 sendMessage → SendMessageAsync 경로로 통일
    setSending(true);
    setExecSteps([]);
    setActiveTaskId(null);
    setActiveSessionForPolling(activeSession!);
    try {
      const res = await sendMessage(activeSession!, userMsg);
      // Backend returns task_id immediately - start polling for progress
      if (res.task_id) {
        setActiveTaskId(res.task_id);
      }
      // If no task_id, parent session status polling will pick it up
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '메시지 전송에 실패했습니다.');
      setSending(false);
    }
    // NOTE: sending=false and cleanup now handled by the parent's activeTaskId polling effect
  }

  async function handleStopExecution() {
    if (!activeTaskId) return;
    try {
      await stopExecution(activeTaskId);
      stopAllPolling();
      setActiveTaskId(null);
      setSending(false);
      addToast('success', '실행이 중단되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '중단에 실패했습니다.');
    }
  }

  // Group action+observation pairs and render execution steps inline
  // skipFinish=true: historic steps에서 finish step을 건너뜀 (assistant 메시지가 이미 최종 응답을 표시하므로)
  function renderExecSteps(steps: ExecutionStep[], isRunning: boolean, skipFinish = false) {
    const elements: React.ReactNode[] = [];
    let i = 0;

    while (i < steps.length) {
      const step = steps[i];

      if (step.step_type === 'thinking' || step.step_type === 'thought') {
        // Thinking/planning text
        elements.push(
          <div key={step.id} className="text-sm text-zinc-300 my-2">
            <Markdown content={step.content || ''} />
          </div>
        );
        i++;
      } else if (step.step_type === 'action') {
        // Pair action with its observation (next step)
        const observation = (i + 1 < steps.length && steps[i + 1].step_type === 'observation')
          ? steps[i + 1] : null;
        const isLastStep = observation ? (i + 2 >= steps.length) : (i + 1 >= steps.length);
        const isStepRunning = isRunning && isLastStep && !observation;

        elements.push(
          <ToolStep
            key={step.id}
            toolName={step.tool_name || 'unknown'}
            toolInput={step.tool_input}
            toolOutput={observation?.tool_output}
            durationMs={observation?.duration_ms}
            isRunning={isStepRunning}
            isError={observation?.tool_output?.startsWith('Error') || false}
          />
        );
        i += observation ? 2 : 1;
      } else if (step.step_type === 'finish') {
        // skipFinish=false (실시간 실행): finish step을 렌더링 (DB에 아직 assistant 메시지가 없으므로)
        // skipFinish=true (과거 히스토리): 건너뜀 (assistant 메시지에 이미 최종 응답이 있으므로)
        if (!skipFinish && step.content) {
          elements.push(
            <div key={step.id} className="text-sm text-zinc-200 my-2">
              <Markdown content={step.content} />
            </div>
          );
        }
        i++;
      } else if (step.step_type === 'error') {
        elements.push(
          <div key={step.id} className="text-sm text-red-400 bg-red-500/10 rounded-lg px-3 py-2 my-1.5">
            {step.content || '오류가 발생했습니다.'}
          </div>
        );
        i++;
      } else {
        // observation without action (shouldn't happen, but handle gracefully)
        i++;
      }
    }

    // Show spinner at end if still running
    if (isRunning && steps.length > 0) {
      const last = steps[steps.length - 1];
      if (last.step_type !== 'finish' && last.step_type !== 'error') {
        elements.push(
          <div key="running-indicator" className="flex items-center gap-2 text-zinc-400 text-xs mt-2">
            <Loader2 className="w-3 h-3 animate-spin" /> 실행 중...
          </div>
        );
      }
    }

    return <>{elements}</>;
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
            {/* Messages + inline execution steps */}
            <div className="flex-1 overflow-y-auto p-4 space-y-4">
              {(() => {
                const hasLiveSteps = execSteps.length > 0;
                const hasFinishStep = execSteps.some(s => s.step_type === 'finish' && s.content);

                // 현재 실행의 finish step과 동일한 마지막 assistant 메시지 스킵
                let skipLastAssistant = false;
                if (hasLiveSteps && hasFinishStep && messages.length > 0) {
                  const lastMsg = messages[messages.length - 1];
                  if (lastMsg.role === 'assistant') {
                    skipLastAssistant = true;
                  }
                }

                return (
                  <>
                    {messages.map((msg, i) => {
                      if (skipLastAssistant && i === messages.length - 1 && msg.role === 'assistant') {
                        return null;
                      }

                      return (
                        <div key={msg.id || i}>
                          {/* assistant 메시지 위에 연결된 과거 실행 단계 표시 */}
                          {msg.role === 'assistant' && msg.task_id && historicSteps[msg.task_id] &&
                            historicSteps[msg.task_id].some(s => s.step_type !== 'finish' && s.step_type !== 'error') && (
                            <div className="flex justify-start mb-2">
                              <div className="max-w-[90%] w-full">
                                {renderExecSteps(historicSteps[msg.task_id], false, true)}
                              </div>
                            </div>
                          )}
                          <div className={`flex ${msg.role === 'user' ? 'justify-end' : 'justify-start'}`}>
                            <div className={`rounded-2xl px-4 py-3 ${
                              msg.role === 'user'
                                ? 'max-w-[80%] bg-blue-600 text-white'
                                : 'max-w-[90%] w-full'
                            }`}>
                              {msg.role === 'user' ? (
                                <p className="whitespace-pre-wrap text-sm">{msg.content}</p>
                              ) : (
                                <div className="text-sm text-zinc-200">
                                  <Markdown content={msg.content} />
                                </div>
                              )}
                              {msg.token_usage && (
                                <p className="text-xs mt-2 opacity-60">
                                  {msg.token_usage.total_tokens} tokens · ${msg.cost?.toFixed(4)}
                                </p>
                              )}
                            </div>
                          </div>
                        </div>
                      );
                    })}

                    {/* 현재 진행 중인 실행 단계 (실시간 폴링) */}
                    {hasLiveSteps && (
                      <div className="flex justify-start">
                        <div className="max-w-[90%] w-full">
                          {renderExecSteps(execSteps, sending || !!activeTaskId)}
                        </div>
                      </div>
                    )}

                    {/* Loading indicator when no steps yet */}
                    {sending && execSteps.length === 0 && (
                      <div className="flex justify-start">
                        <div className="flex items-center gap-2 text-zinc-400 text-sm px-1">
                          <Loader2 className="w-4 h-4 animate-spin" />
                          <span>에이전트가 작업을 준비하고 있습니다...</span>
                        </div>
                      </div>
                    )}
                  </>
                );
              })()}
              <div ref={messagesEndRef} />
            </div>

            {/* Input */}
            <form onSubmit={handleSend} className="p-3 border-t border-zinc-800">
              <div className="flex gap-2">
                <input value={input} onChange={e => setInput(e.target.value)} placeholder="메시지를 입력하세요..."
                  className="flex-1 px-4 py-2.5 bg-zinc-800 border border-zinc-700 rounded-xl text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500" disabled={sending} />
                {sending ? (
                  <button type="button" onClick={handleStopExecution}
                    className="px-4 py-2.5 bg-red-600 hover:bg-red-700 text-white rounded-xl flex items-center gap-1.5"
                    title="실행 중단">
                    <Square className="w-4 h-4" />
                  </button>
                ) : (
                  <button type="submit" disabled={!input.trim()}
                    className="px-4 py-2.5 bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white rounded-xl">
                    <Send className="w-4 h-4" />
                  </button>
                )}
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
          <div className="px-6 py-8 text-center"><TerminalIcon className="w-8 h-8 text-zinc-600 mx-auto mb-2" /><p className="text-zinc-400">아직 작업이 없습니다</p></div>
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

// ============ Files Tab ============
interface FileEntry {
  name: string;
  type: string;
  size: string;
  permissions: string;
}

function FilesTab({ sandboxId }: { sandboxId: string }) {
  const { addToast } = useToast();
  const [currentPath, setCurrentPath] = useState('/workspace');
  const [files, setFiles] = useState<FileEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [selectedFile, setSelectedFile] = useState<string | null>(null);
  const [fileContent, setFileContent] = useState<string>('');
  const [loadingContent, setLoadingContent] = useState(false);

  useEffect(() => {
    loadFiles(currentPath);
  }, [currentPath, sandboxId]);

  async function loadFiles(path: string) {
    setLoading(true);
    try {
      const res = await listFiles(sandboxId, path);
      setFiles(res.files || []);
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '파일 목록을 불러올 수 없습니다.');
      setFiles([]);
    } finally {
      setLoading(false);
    }
  }

  async function handleFileClick(entry: FileEntry) {
    if (entry.type === 'dir') {
      const newPath = currentPath === '/' ? `/${entry.name}` : `${currentPath}/${entry.name}`;
      setCurrentPath(newPath);
      setSelectedFile(null);
      setFileContent('');
    } else {
      const filePath = `${currentPath}/${entry.name}`;
      setSelectedFile(filePath);
      setLoadingContent(true);
      try {
        const res = await getFileContent(sandboxId, filePath);
        setFileContent(res.content);
      } catch (error) {
        setFileContent('파일 내용을 불러올 수 없습니다.');
        addToast('error', error instanceof ApiError ? error.message : '파일을 읽을 수 없습니다.');
      } finally {
        setLoadingContent(false);
      }
    }
  }

  function handleNavigateUp() {
    const parts = currentPath.split('/').filter(Boolean);
    if (parts.length > 1) {
      setCurrentPath('/' + parts.slice(0, -1).join('/'));
    } else {
      setCurrentPath('/');
    }
    setSelectedFile(null);
    setFileContent('');
  }

  const pathParts = currentPath.split('/').filter(Boolean);

  return (
    <div className="flex gap-4 h-[calc(100vh-280px)] min-h-[500px]">
      {/* File list */}
      <div className="w-80 flex-shrink-0 bg-zinc-900 border border-zinc-800 rounded-xl overflow-hidden flex flex-col">
        {/* Breadcrumb */}
        <div className="p-3 border-b border-zinc-800">
          <div className="flex items-center gap-1 text-sm">
            <button onClick={() => { setCurrentPath('/'); setSelectedFile(null); setFileContent(''); }}
              className="text-zinc-400 hover:text-white">/</button>
            {pathParts.map((part, i) => (
              <span key={i} className="flex items-center gap-1">
                <ChevronRight className="w-3 h-3 text-zinc-600" />
                <button onClick={() => {
                  setCurrentPath('/' + pathParts.slice(0, i + 1).join('/'));
                  setSelectedFile(null);
                  setFileContent('');
                }} className="text-zinc-400 hover:text-white">{part}</button>
              </span>
            ))}
          </div>
        </div>

        {/* Actions */}
        <div className="px-3 py-2 border-b border-zinc-800 flex gap-2">
          <button onClick={handleNavigateUp} disabled={currentPath === '/'}
            className="px-2 py-1 bg-zinc-800 hover:bg-zinc-700 disabled:opacity-30 text-zinc-300 text-xs rounded">
            .. 상위
          </button>
          <button onClick={() => loadFiles(currentPath)}
            className="px-2 py-1 bg-zinc-800 hover:bg-zinc-700 text-zinc-300 text-xs rounded flex items-center gap-1">
            <RefreshCw className="w-3 h-3" /> 새로고침
          </button>
        </div>

        {/* File list */}
        <div className="flex-1 overflow-y-auto">
          {loading ? (
            <div className="flex items-center justify-center py-8">
              <RefreshCw className="w-5 h-5 text-zinc-400 animate-spin" />
            </div>
          ) : files.length === 0 ? (
            <div className="p-4 text-center text-zinc-500 text-sm">파일이 없습니다</div>
          ) : (
            <div className="divide-y divide-zinc-800/50">
              {/* Sort: directories first, then files */}
              {[...files].sort((a, b) => {
                if (a.type === 'dir' && b.type !== 'dir') return -1;
                if (a.type !== 'dir' && b.type === 'dir') return 1;
                return a.name.localeCompare(b.name);
              }).map(entry => (
                <button key={entry.name} onClick={() => handleFileClick(entry)}
                  className={`w-full text-left px-3 py-2.5 text-sm transition-colors hover:bg-zinc-800/50 flex items-center gap-2.5 ${
                    selectedFile === `${currentPath}/${entry.name}` ? 'bg-zinc-800 text-white' : 'text-zinc-300'
                  }`}>
                  {entry.type === 'dir' ? (
                    <Folder className="w-4 h-4 text-yellow-400 flex-shrink-0" />
                  ) : (
                    <File className="w-4 h-4 text-zinc-500 flex-shrink-0" />
                  )}
                  <span className="truncate flex-1">{entry.name}</span>
                  <span className="text-xs text-zinc-600 flex-shrink-0">
                    {entry.type === 'dir' ? '' : formatFileSize(entry.size)}
                  </span>
                </button>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* File content viewer */}
      <div className="flex-1 bg-zinc-900 border border-zinc-800 rounded-xl overflow-hidden flex flex-col">
        {!selectedFile ? (
          <div className="flex-1 flex items-center justify-center text-zinc-500">
            <div className="text-center">
              <File className="w-12 h-12 mx-auto mb-3 opacity-50" />
              <p>파일을 선택하세요</p>
              <p className="text-sm mt-1">왼쪽 목록에서 파일을 클릭하면 내용을 볼 수 있습니다</p>
            </div>
          </div>
        ) : (
          <>
            <div className="px-4 py-3 border-b border-zinc-800 flex items-center justify-between">
              <div className="flex items-center gap-2">
                <File className="w-4 h-4 text-zinc-400" />
                <span className="text-sm font-medium text-white">{selectedFile}</span>
              </div>
              <button
                onClick={async () => {
                  if (!selectedFile) return;
                  try {
                    await downloadFile(sandboxId, selectedFile);
                    addToast('success', '파일 다운로드 시작');
                  } catch {
                    addToast('error', '파일 다운로드 실패');
                  }
                }}
                className="flex items-center gap-1.5 px-3 py-1.5 text-sm text-zinc-400 hover:text-white hover:bg-zinc-800 rounded-lg transition-colors"
                title="파일 다운로드"
              >
                <Download className="w-4 h-4" />
                <span className="hidden sm:inline">다운로드</span>
              </button>
            </div>
            <div className="flex-1 overflow-auto p-4">
              {loadingContent ? (
                <div className="flex items-center justify-center py-8">
                  <RefreshCw className="w-5 h-5 text-zinc-400 animate-spin" />
                </div>
              ) : (
                <pre className="text-sm text-zinc-300 font-mono whitespace-pre-wrap break-words leading-relaxed">
                  {fileContent || '(빈 파일)'}
                </pre>
              )}
            </div>
          </>
        )}
      </div>
    </div>
  );
}

function formatFileSize(sizeStr: string): string {
  const bytes = parseInt(sizeStr, 10);
  if (isNaN(bytes)) return sizeStr;
  if (bytes < 1024) return `${bytes}B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)}K`;
  return `${(bytes / (1024 * 1024)).toFixed(1)}M`;
}

// ============ Usage Tab ============
function UsageTab({ sandboxId }: { sandboxId: string }) {
  const [sandboxUsage, setSandboxUsage] = useState<UsageSummary | null>(null);
  const [totalUsage, setTotalUsage] = useState<UsageSummary | null>(null);
  const [period, setPeriod] = useState('all');

  useEffect(() => { loadUsage(); }, [period, sandboxId]);

  async function loadUsage() {
    try {
      const [sbx, total] = await Promise.all([
        getSandboxUsage(sandboxId, period),
        getUsage(period === 'all' ? 'monthly' : period),
      ]);
      setSandboxUsage(sbx);
      setTotalUsage(total);
    } catch { /* ignore */ }
  }

  return (
    <div className="space-y-6">
      {/* Sandbox usage */}
      <div className="flex items-center gap-4">
        <h2 className="text-lg font-semibold text-white">이 샌드박스 사용량</h2>
        <select value={period} onChange={e => setPeriod(e.target.value)}
          className="px-3 py-1.5 bg-zinc-800 border border-zinc-700 rounded-lg text-sm text-white">
          <option value="all">전체</option>
          <option value="monthly">월간</option>
          <option value="daily">일간</option>
        </select>
      </div>
      {sandboxUsage && (
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-5">
            <p className="text-sm text-zinc-400">샌드박스 비용</p>
            <p className="text-2xl font-bold text-white mt-1">${sandboxUsage.total_cost?.toFixed(4)}</p>
          </div>
          <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-5">
            <p className="text-sm text-zinc-400">입력 토큰</p>
            <p className="text-2xl font-bold text-white mt-1">{(sandboxUsage.total_input_tokens || 0).toLocaleString()}</p>
          </div>
          <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-5">
            <p className="text-sm text-zinc-400">출력 토큰</p>
            <p className="text-2xl font-bold text-white mt-1">{(sandboxUsage.total_output_tokens || 0).toLocaleString()}</p>
          </div>
        </div>
      )}
      {!sandboxUsage && <p className="text-zinc-500">사용 기록이 없습니다.</p>}

      {/* Total usage (all sandboxes) */}
      {totalUsage && (
        <>
          <h2 className="text-lg font-semibold text-white pt-4 border-t border-zinc-800">전체 사용량 (월간)</h2>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            <div className="bg-zinc-900/50 border border-zinc-800 rounded-xl p-5">
              <p className="text-sm text-zinc-500">전체 비용</p>
              <p className="text-xl font-bold text-zinc-300 mt-1">${totalUsage.total_cost?.toFixed(4)}</p>
            </div>
            <div className="bg-zinc-900/50 border border-zinc-800 rounded-xl p-5">
              <p className="text-sm text-zinc-500">전체 입력 토큰</p>
              <p className="text-xl font-bold text-zinc-300 mt-1">{(totalUsage.total_input_tokens || 0).toLocaleString()}</p>
            </div>
            <div className="bg-zinc-900/50 border border-zinc-800 rounded-xl p-5">
              <p className="text-sm text-zinc-500">전체 출력 토큰</p>
              <p className="text-xl font-bold text-zinc-300 mt-1">{(totalUsage.total_output_tokens || 0).toLocaleString()}</p>
            </div>
          </div>
        </>
      )}
    </div>
  );
}

// ============ Terminal Tab ============
function TerminalTab({ sandboxId }: { sandboxId: string }) {
  const [ports, setPorts] = useState<PortForwardInfo[]>([]);
  const [portInput, setPortInput] = useState('');
  const [loading, setLoading] = useState(false);

  const loadPorts = async () => {
    try {
      const data = await listExposedPorts(sandboxId);
      setPorts(data || []);
    } catch { /* ignore */ }
  };

  useEffect(() => { loadPorts(); }, [sandboxId]);

  const handleExpose = async () => {
    const port = parseInt(portInput);
    if (!port || port < 1 || port > 65535) return;
    setLoading(true);
    try {
      await exposePort(sandboxId, port);
      setPortInput('');
      await loadPorts();
    } catch (err) {
      alert(err instanceof ApiError ? err.message : '포트 열기 실패');
    } finally {
      setLoading(false);
    }
  };

  const handleUnexpose = async (port: number) => {
    try {
      await unexposePort(sandboxId, port);
      await loadPorts();
    } catch { /* ignore */ }
  };

  return (
    <div className="space-y-4">
      {/* Terminal */}
      <div className="bg-zinc-900 rounded-xl border border-zinc-800 p-2" style={{ height: '400px' }}>
        <Suspense fallback={<div className="flex items-center justify-center h-full text-zinc-400">터미널 로딩 중...</div>}>
          <SandboxTerminal sandboxId={sandboxId} isActive={true} />
        </Suspense>
      </div>

      {/* Port Management */}
      <div className="bg-zinc-900 rounded-xl border border-zinc-800 p-4">
        <h3 className="text-sm font-semibold text-white mb-3">포트 포워딩</h3>
        <p className="text-xs text-zinc-500 mb-3">
          터미널에서 웹서버를 실행한 후, 해당 포트를 열면 로컬 브라우저에서 접근할 수 있습니다.
        </p>

        {/* Open port form */}
        <div className="flex gap-2 mb-4">
          <input
            type="number"
            min="1"
            max="65535"
            placeholder="포트 번호 (예: 8000)"
            value={portInput}
            onChange={e => setPortInput(e.target.value)}
            onKeyDown={e => e.key === 'Enter' && handleExpose()}
            className="flex-1 px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white text-sm placeholder-zinc-500 focus:outline-none focus:ring-1 focus:ring-blue-500"
          />
          <button
            onClick={handleExpose}
            disabled={loading || !portInput}
            className="px-4 py-2 bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-sm rounded-lg font-medium"
          >
            {loading ? '열는 중...' : '포트 열기'}
          </button>
        </div>

        {/* Active ports list */}
        {ports.length > 0 && (
          <div className="space-y-2">
            {ports.map(p => (
              <div key={p.port} className="flex items-center justify-between bg-zinc-800 rounded-lg px-4 py-2">
                <div className="flex items-center gap-3">
                  <span className="text-green-400 text-xs font-mono">:{p.port}</span>
                  <span className="text-zinc-500 text-xs">→</span>
                  <a
                    href={p.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-blue-400 hover:text-blue-300 text-sm underline"
                  >
                    {p.url}
                  </a>
                </div>
                <button
                  onClick={() => handleUnexpose(p.port)}
                  className="text-xs text-red-400 hover:text-red-300 px-2 py-1 rounded hover:bg-zinc-700"
                >
                  닫기
                </button>
              </div>
            ))}
          </div>
        )}

        {ports.length === 0 && (
          <p className="text-xs text-zinc-600">열린 포트가 없습니다.</p>
        )}
      </div>
    </div>
  );
}

// ============ Skills Tab ============

const SKILL_ICONS: Record<string, string> = {
  pptx: '📊',
  docx: '📝',
  pdf: '📄',
  xlsx: '📈',
};

function SkillsTab({ sandboxId }: { sandboxId: string }) {
  const [skills, setSkills] = useState<SkillInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [actionInProgress, setActionInProgress] = useState<string | null>(null);
  const { addToast } = useToast();

  const fetchSkills = useCallback(async () => {
    try {
      const res = await listSandboxSkills(sandboxId);
      setSkills(res.skills || []);
    } catch {
      addToast('error', '스킬 목록을 불러오지 못했습니다');
    } finally {
      setLoading(false);
    }
  }, [sandboxId, addToast]);

  useEffect(() => { fetchSkills(); }, [fetchSkills]);

  // Poll for installing status
  const hasInstalling = skills.some(s => s.status === 'installing');
  useEffect(() => {
    if (!hasInstalling) return;
    const interval = setInterval(fetchSkills, 3000);
    return () => clearInterval(interval);
  }, [hasInstalling, fetchSkills]);

  const handleInstall = async (skillName: string) => {
    setActionInProgress(skillName);
    try {
      await installSkill(sandboxId, skillName);
      addToast('success', `${skillName} 스킬 설치 시작`);
      await fetchSkills();
    } catch {
      addToast('error', `${skillName} 설치 실패`);
    } finally {
      setActionInProgress(null);
    }
  };

  const handleRemove = async (skillName: string) => {
    setActionInProgress(skillName);
    try {
      await removeSkill(sandboxId, skillName);
      addToast('success', `${skillName} 스킬 제거됨`);
      await fetchSkills();
    } catch {
      addToast('error', `${skillName} 제거 실패`);
    } finally {
      setActionInProgress(null);
    }
  };

  if (loading) {
    return (
      <div className="flex items-center justify-center h-64">
        <Loader2 className="w-6 h-6 animate-spin text-zinc-400" />
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h3 className="text-lg font-semibold text-white">스킬</h3>
          <p className="text-sm text-zinc-400 mt-1">
            에이전트가 전문 작업을 수행할 수 있도록 스킬을 설치하세요. 설치된 스킬은 에이전트가 자동으로 인식합니다.
          </p>
        </div>
        <button onClick={fetchSkills} className="p-2 text-zinc-400 hover:text-white hover:bg-zinc-800 rounded-lg">
          <RefreshCw className="w-4 h-4" />
        </button>
      </div>

      {skills.length === 0 && (
        <div className="text-center py-12 text-zinc-500">
          <Puzzle className="w-12 h-12 mx-auto mb-3 opacity-50" />
          <p>사용 가능한 스킬이 없습니다.</p>
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        {skills.map(skill => (
          <div key={skill.name} className={`p-4 rounded-xl border transition-colors ${
            skill.installed
              ? 'bg-blue-500/5 border-blue-500/20'
              : 'bg-zinc-900 border-zinc-800 hover:border-zinc-700'
          }`}>
            <div className="flex items-start justify-between">
              <div className="flex items-center gap-3">
                <span className="text-2xl">{SKILL_ICONS[skill.name] || '🧩'}</span>
                <div>
                  <h4 className="font-medium text-white">{skill.name}</h4>
                  <span className={`inline-block mt-1 text-xs px-2 py-0.5 rounded-full ${
                    skill.status === 'installed'
                      ? 'bg-green-500/10 text-green-400'
                      : skill.status === 'installing'
                      ? 'bg-yellow-500/10 text-yellow-400'
                      : skill.status === 'failed'
                      ? 'bg-red-500/10 text-red-400'
                      : 'bg-zinc-800 text-zinc-400'
                  }`}>
                    {skill.status === 'installed' ? '설치됨' :
                     skill.status === 'installing' ? '설치 중...' :
                     skill.status === 'failed' ? '설치 실패' : '미설치'}
                  </span>
                </div>
              </div>

              {actionInProgress === skill.name ? (
                <Loader2 className="w-5 h-5 animate-spin text-zinc-400" />
              ) : skill.installed ? (
                <button
                  onClick={() => handleRemove(skill.name)}
                  className="p-2 text-zinc-400 hover:text-red-400 hover:bg-zinc-800 rounded-lg transition-colors"
                  title="스킬 제거"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              ) : skill.status !== 'installing' ? (
                <button
                  onClick={() => handleInstall(skill.name)}
                  className="flex items-center gap-1.5 px-3 py-1.5 bg-blue-600 hover:bg-blue-700 text-white text-sm rounded-lg transition-colors"
                >
                  <Download className="w-3.5 h-3.5" />설치
                </button>
              ) : null}
            </div>

            <p className="text-sm text-zinc-400 mt-3 line-clamp-2">
              {skill.description || '설명 없음'}
            </p>
          </div>
        ))}
      </div>
    </div>
  );
}
