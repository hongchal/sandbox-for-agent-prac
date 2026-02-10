import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Bot, Cpu, HardDrive, MemoryStick, Play, Plus, RefreshCw, Trash2, User, X } from 'lucide-react';
import { getAgents, createSandbox, deleteAgent, ApiError } from '../api/client';
import { useToast } from '../hooks/useToast';
import type { Agent } from '../types';

type TabId = 'all' | 'system' | 'mine';

const RESOURCE_PRESETS = [
  { label: 'Small', cpu: '0.5', memory: '256Mi', storage: '1Gi', description: '경량 작업' },
  { label: 'Medium', cpu: '1', memory: '512Mi', storage: '2Gi', description: '일반 개발' },
  { label: 'Large', cpu: '2', memory: '1Gi', storage: '5Gi', description: '빌드/분석' },
  { label: 'XLarge', cpu: '4', memory: '2Gi', storage: '10Gi', description: '대규모 작업' },
];

export default function AgentsPage() {
  const navigate = useNavigate();
  const { addToast } = useToast();
  const [agents, setAgents] = useState<Agent[]>([]);
  const [loading, setLoading] = useState(true);
  const [creating, setCreating] = useState<string | null>(null);
  const [activeTab, setActiveTab] = useState<TabId>('all');
  // Resource config modal state
  const [configAgent, setConfigAgent] = useState<string | null>(null);
  const [selectedPreset, setSelectedPreset] = useState(1); // default: Medium
  const [isCustom, setIsCustom] = useState(false);
  const [customCpu, setCustomCpu] = useState('1');
  const [customMemory, setCustomMemory] = useState('512');   // number in Mi
  const [customStorage, setCustomStorage] = useState('2');   // number in Gi

  useEffect(() => { loadAgents(); }, []);

  async function loadAgents() {
    setLoading(true);
    try {
      const response = await getAgents();
      setAgents(response.agents || []);
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '에이전트 목록을 불러올 수 없습니다.');
    } finally {
      setLoading(false);
    }
  }

  function openCreateModal(agentId: string) {
    setConfigAgent(agentId);
    setSelectedPreset(1);
    setIsCustom(false);
  }

  async function handleCreateSandbox() {
    if (!configAgent) return;
    let cpu: string, memory: string, storage: string;
    if (isCustom) {
      cpu = customCpu;
      memory = `${customMemory}Mi`;
      storage = `${customStorage}Gi`;
    } else {
      const preset = RESOURCE_PRESETS[selectedPreset];
      cpu = preset.cpu;
      memory = preset.memory;
      storage = preset.storage;
    }
    setCreating(configAgent);
    setConfigAgent(null);
    try {
      const sandbox = await createSandbox({
        agent_id: configAgent,
        cpu_limit: cpu,
        memory_limit: memory,
        storage_limit: storage,
      });
      addToast('success', '샌드박스가 생성되었습니다.');
      navigate(`/sandboxes/${sandbox.id}`);
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '샌드박스 생성에 실패했습니다.');
    } finally {
      setCreating(null);
    }
  }

  async function handleDelete(agentId: string) {
    if (!confirm('이 에이전트를 삭제하시겠습니까?')) return;
    try {
      await deleteAgent(agentId);
      setAgents(prev => prev.filter(a => a.id !== agentId));
      addToast('success', '에이전트가 삭제되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '삭제에 실패했습니다.');
    }
  }

  const systemAgents = agents.filter(a => !a.owner_id);
  const myAgents = agents.filter(a => a.owner_id);
  const filteredAgents = activeTab === 'system' ? systemAgents : activeTab === 'mine' ? myAgents : agents;

  const tabs: { id: TabId; label: string; count: number }[] = [
    { id: 'all', label: '전체', count: agents.length },
    { id: 'system', label: '시스템 템플릿', count: systemAgents.length },
    { id: 'mine', label: '내 에이전트', count: myAgents.length },
  ];

  if (loading) {
    return <div className="flex items-center justify-center py-12"><RefreshCw className="w-8 h-8 text-zinc-400 animate-spin" /></div>;
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-white">에이전트</h1>
          <p className="text-zinc-400 mt-1">에이전트를 만들고 샌드박스에서 실행하세요</p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={loadAgents} className="p-2 text-zinc-400 hover:text-white hover:bg-zinc-800 rounded-lg">
            <RefreshCw className="w-5 h-5" />
          </button>
          <button onClick={() => navigate('/agents/new')}
            className="flex items-center gap-2 px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-sm font-medium">
            <Plus className="w-4 h-4" />새 에이전트 만들기
          </button>
        </div>
      </div>

      {/* Tabs */}
      <div className="flex gap-1 border-b border-zinc-800">
        {tabs.map(tab => (
          <button key={tab.id} onClick={() => setActiveTab(tab.id)}
            className={`px-4 py-3 text-sm font-medium border-b-2 transition-colors ${
              activeTab === tab.id ? 'border-blue-500 text-white' : 'border-transparent text-zinc-400 hover:text-white'
            }`}>
            {tab.label} <span className="text-zinc-500 ml-1">({tab.count})</span>
          </button>
        ))}
      </div>

      {/* Agent grid */}
      {filteredAgents.length === 0 ? (
        <div className="text-center py-12 bg-zinc-900 border border-zinc-800 rounded-xl">
          <Bot className="w-12 h-12 text-zinc-600 mx-auto mb-4" />
          <p className="text-zinc-400">
            {activeTab === 'mine' ? '직접 만든 에이전트가 없습니다' : '등록된 에이전트가 없습니다'}
          </p>
          {activeTab === 'mine' && (
            <button onClick={() => navigate('/agents/new')}
              className="mt-4 px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-sm">
              첫 에이전트 만들기
            </button>
          )}
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
          {filteredAgents.map(agent => (
            <div key={agent.id} className="bg-zinc-900 border border-zinc-800 rounded-xl p-6 hover:border-zinc-700 transition-colors">
              <div className="flex items-start justify-between mb-4">
                <div className="p-3 bg-blue-500/10 rounded-lg">
                  {agent.owner_id ? <User className="w-6 h-6 text-green-500" /> : <Bot className="w-6 h-6 text-blue-500" />}
                </div>
                <div className="flex items-center gap-2">
                  {agent.owner_id && (
                    <span className="px-2 py-1 text-xs font-medium bg-green-500/10 text-green-400 rounded">내 에이전트</span>
                  )}
                  <span className="px-2 py-1 text-xs font-medium bg-zinc-800 text-zinc-400 rounded">v{agent.version}</span>
                </div>
              </div>
              <h3 className="text-lg font-semibold text-white mb-2">{agent.name}</h3>
              <p className="text-sm text-zinc-400 mb-4 line-clamp-2">{agent.description || '설명 없음'}</p>
              <div className="flex items-center gap-2 text-xs text-zinc-500 mb-4">
                <Cpu className="w-4 h-4" />
                <span>{agent.spec?.llm?.model || 'N/A'}</span>
              </div>
              <div className="flex items-center gap-2">
                <button onClick={() => openCreateModal(agent.id)} disabled={creating === agent.id}
                  className="flex-1 flex items-center justify-center gap-2 px-4 py-2 bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white rounded-lg text-sm">
                  {creating === agent.id ? <RefreshCw className="w-4 h-4 animate-spin" /> : <Play className="w-4 h-4" />}
                  {creating === agent.id ? '생성 중...' : '실행'}
                </button>
                {agent.owner_id && (
                  <button onClick={() => handleDelete(agent.id)}
                    className="p-2 text-zinc-400 hover:text-red-400 hover:bg-zinc-800 rounded-lg">
                    <Trash2 className="w-4 h-4" />
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}
      {/* Resource Config Modal */}
      {configAgent && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm" onClick={() => setConfigAgent(null)}>
          <div className="bg-zinc-900 border border-zinc-700 rounded-2xl p-6 w-full max-w-lg shadow-2xl" onClick={e => e.stopPropagation()}>
            <div className="flex items-center justify-between mb-5">
              <h2 className="text-lg font-semibold text-white">샌드박스 리소스 설정</h2>
              <button onClick={() => setConfigAgent(null)} className="p-1 text-zinc-400 hover:text-white rounded"><X className="w-5 h-5" /></button>
            </div>

            {/* Preset / Custom toggle */}
            <div className="flex gap-1 mb-4 bg-zinc-800 rounded-lg p-1">
              <button onClick={() => setIsCustom(false)}
                className={`flex-1 py-1.5 text-sm rounded-md transition-colors ${!isCustom ? 'bg-zinc-700 text-white' : 'text-zinc-400 hover:text-white'}`}>
                프리셋
              </button>
              <button onClick={() => setIsCustom(true)}
                className={`flex-1 py-1.5 text-sm rounded-md transition-colors ${isCustom ? 'bg-zinc-700 text-white' : 'text-zinc-400 hover:text-white'}`}>
                커스텀
              </button>
            </div>

            {!isCustom ? (
              <div className="grid grid-cols-2 gap-3 mb-6">
                {RESOURCE_PRESETS.map((preset, i) => (
                  <button key={preset.label} onClick={() => setSelectedPreset(i)}
                    className={`p-4 rounded-xl border-2 text-left transition-all ${
                      selectedPreset === i ? 'border-blue-500 bg-blue-500/10' : 'border-zinc-700 hover:border-zinc-600 bg-zinc-800/50'
                    }`}>
                    <div className="text-white font-semibold mb-1">{preset.label}</div>
                    <div className="text-xs text-zinc-400 mb-2">{preset.description}</div>
                    <div className="space-y-1 text-xs">
                      <div className="flex items-center gap-1.5 text-zinc-300">
                        <Cpu className="w-3 h-3 text-blue-400" /> CPU {preset.cpu} 코어
                      </div>
                      <div className="flex items-center gap-1.5 text-zinc-300">
                        <MemoryStick className="w-3 h-3 text-green-400" /> 메모리 {preset.memory}
                      </div>
                      <div className="flex items-center gap-1.5 text-zinc-300">
                        <HardDrive className="w-3 h-3 text-yellow-400" /> 스토리지 {preset.storage}
                      </div>
                    </div>
                  </button>
                ))}
              </div>
            ) : (
              <div className="space-y-4 mb-6">
                <div>
                  <label className="flex items-center gap-2 text-sm text-zinc-300 mb-2">
                    <Cpu className="w-4 h-4 text-blue-400" /> CPU (코어)
                  </label>
                  <input type="number" min="0.25" max="8" step="0.25" value={customCpu}
                    onChange={e => setCustomCpu(e.target.value)}
                    className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white focus:outline-none focus:border-blue-500" />
                  <p className="text-xs text-zinc-500 mt-1">0.25 ~ 8 코어</p>
                </div>
                <div>
                  <label className="flex items-center gap-2 text-sm text-zinc-300 mb-2">
                    <MemoryStick className="w-4 h-4 text-green-400" /> 메모리 (Mi)
                  </label>
                  <input type="number" min="128" max="8192" step="128" value={customMemory}
                    onChange={e => setCustomMemory(e.target.value)}
                    className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white focus:outline-none focus:border-blue-500" />
                  <p className="text-xs text-zinc-500 mt-1">128Mi ~ 8192Mi (8Gi)</p>
                </div>
                <div>
                  <label className="flex items-center gap-2 text-sm text-zinc-300 mb-2">
                    <HardDrive className="w-4 h-4 text-yellow-400" /> 스토리지 (Gi)
                  </label>
                  <input type="number" min="1" max="50" step="1" value={customStorage}
                    onChange={e => setCustomStorage(e.target.value)}
                    className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white focus:outline-none focus:border-blue-500" />
                  <p className="text-xs text-zinc-500 mt-1">1Gi ~ 50Gi</p>
                </div>
              </div>
            )}

            <div className="flex gap-3">
              <button onClick={() => setConfigAgent(null)}
                className="flex-1 px-4 py-2.5 border border-zinc-700 text-zinc-300 hover:text-white hover:bg-zinc-800 rounded-lg text-sm">
                취소
              </button>
              <button onClick={handleCreateSandbox}
                className="flex-1 px-4 py-2.5 bg-blue-600 hover:bg-blue-700 text-white rounded-lg text-sm font-medium">
                샌드박스 생성
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
