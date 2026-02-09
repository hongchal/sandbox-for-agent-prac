import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { ArrowLeft, Save, RefreshCw } from 'lucide-react';
import { createAgent, ApiError } from '../api/client';
import { useToast } from '../hooks/useToast';

const AVAILABLE_TOOLS = [
  { name: 'read_file', description: 'Read file contents', type: 'filesystem', label: '파일 읽기' },
  { name: 'write_file', description: 'Write content to a file', type: 'filesystem', label: '파일 쓰기' },
  { name: 'shell', description: 'Execute shell commands', type: 'shell', label: '셸 명령어 실행' },
  { name: 'list_files', description: 'List files in directory', type: 'filesystem', label: '파일 목록' },
  { name: 'search', description: 'Search for text in files', type: 'filesystem', label: '파일 검색' },
  { name: 'git', description: 'Git operations', type: 'git', label: 'Git 작업' },
  { name: 'web_browse', description: 'Browse web pages', type: 'web', label: '웹 브라우징' },
  { name: 'python_exec', description: 'Execute Python scripts', type: 'runtime', label: 'Python 실행' },
];

export default function AgentBuilderPage() {
  const navigate = useNavigate();
  const { addToast } = useToast();
  const [saving, setSaving] = useState(false);

  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [systemPrompt, setSystemPrompt] = useState('');
  const [provider, setProvider] = useState('anthropic');
  const [modelName, setModelName] = useState('claude-sonnet-4-20250514');
  const [selectedTools, setSelectedTools] = useState<Set<string>>(new Set(['read_file', 'write_file', 'shell']));
  const [cpu, setCpu] = useState('1');
  const [memory, setMemory] = useState('512Mi');

  function toggleTool(toolName: string) {
    setSelectedTools(prev => {
      const next = new Set(prev);
      if (next.has(toolName)) next.delete(toolName);
      else next.add(toolName);
      return next;
    });
  }

  async function handleSave(e: React.FormEvent) {
    e.preventDefault();
    if (!name.trim()) { addToast('error', '에이전트 이름을 입력하세요.'); return; }
    if (!systemPrompt.trim()) { addToast('error', '시스템 프롬프트를 입력하세요.'); return; }

    setSaving(true);
    try {
      const tools = AVAILABLE_TOOLS
        .filter(t => selectedTools.has(t.name))
        .map(t => ({ name: t.name, description: t.description, type: t.type }));

      await createAgent({
        name, description, system_prompt: systemPrompt,
        provider, model_name: modelName, tools, cpu, memory,
      });
      addToast('success', '에이전트가 생성되었습니다.');
      navigate('/agents');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '에이전트 생성에 실패했습니다.');
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="space-y-6 max-w-3xl mx-auto">
      {/* Header */}
      <div className="flex items-center gap-4">
        <button onClick={() => navigate('/agents')} className="p-2 text-zinc-400 hover:text-white hover:bg-zinc-800 rounded-lg">
          <ArrowLeft className="w-5 h-5" />
        </button>
        <div>
          <h1 className="text-2xl font-bold text-white">새 에이전트 만들기</h1>
          <p className="text-zinc-400 mt-1">에이전트의 역할, 도구, 모델을 설정하세요</p>
        </div>
      </div>

      <form onSubmit={handleSave} className="space-y-6">
        {/* Basic info */}
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6 space-y-4">
          <h2 className="text-lg font-semibold text-white">기본 정보</h2>
          <div>
            <label className="block text-sm font-medium text-zinc-400 mb-1">에이전트 이름 *</label>
            <input value={name} onChange={e => setName(e.target.value)} placeholder="예: 코드 리뷰어"
              className="w-full px-4 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500" />
          </div>
          <div>
            <label className="block text-sm font-medium text-zinc-400 mb-1">설명</label>
            <input value={description} onChange={e => setDescription(e.target.value)} placeholder="에이전트가 하는 일을 간단히 설명"
              className="w-full px-4 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500" />
          </div>
        </div>

        {/* System prompt */}
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6 space-y-4">
          <h2 className="text-lg font-semibold text-white">시스템 프롬프트 *</h2>
          <p className="text-sm text-zinc-500">에이전트의 역할과 행동 방식을 정의합니다.</p>
          <textarea value={systemPrompt} onChange={e => setSystemPrompt(e.target.value)} rows={8}
            placeholder={"You are an expert code reviewer. Your task is to:\n1. Review code for quality and best practices\n2. Identify potential bugs\n3. Suggest improvements"}
            className="w-full px-4 py-3 bg-zinc-800 border border-zinc-700 rounded-lg text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500 resize-none font-mono text-sm" />
        </div>

        {/* Model selection */}
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6 space-y-4">
          <h2 className="text-lg font-semibold text-white">LLM 모델</h2>
          <div className="grid grid-cols-2 gap-4">
            <div>
              <label className="block text-sm font-medium text-zinc-400 mb-1">Provider</label>
              <select value={provider} onChange={e => setProvider(e.target.value)}
                className="w-full px-4 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white">
                <option value="anthropic">Anthropic</option>
                <option value="openai">OpenAI</option>
              </select>
            </div>
            <div>
              <label className="block text-sm font-medium text-zinc-400 mb-1">모델</label>
              <input value={modelName} onChange={e => setModelName(e.target.value)}
                className="w-full px-4 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500" />
            </div>
          </div>
        </div>

        {/* Tools */}
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6 space-y-4">
          <h2 className="text-lg font-semibold text-white">도구</h2>
          <p className="text-sm text-zinc-500">에이전트가 샌드박스에서 사용할 수 있는 도구를 선택하세요.</p>
          <div className="grid grid-cols-2 gap-3">
            {AVAILABLE_TOOLS.map(tool => (
              <label key={tool.name}
                className={`flex items-center gap-3 p-3 rounded-lg border cursor-pointer transition-colors ${
                  selectedTools.has(tool.name) ? 'border-blue-500 bg-blue-500/10' : 'border-zinc-700 hover:border-zinc-600'
                }`}>
                <input type="checkbox" checked={selectedTools.has(tool.name)} onChange={() => toggleTool(tool.name)}
                  className="w-4 h-4 rounded border-zinc-600 text-blue-500 focus:ring-blue-500 bg-zinc-800" />
                <div>
                  <p className="text-sm font-medium text-white">{tool.label}</p>
                  <p className="text-xs text-zinc-500">{tool.description}</p>
                </div>
              </label>
            ))}
          </div>
        </div>

        {/* Resources */}
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6 space-y-4">
          <h2 className="text-lg font-semibold text-white">리소스 제한</h2>
          <div className="grid grid-cols-2 gap-4">
            <div>
              <label className="block text-sm font-medium text-zinc-400 mb-1">CPU</label>
              <select value={cpu} onChange={e => setCpu(e.target.value)}
                className="w-full px-4 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white">
                <option value="0.5">0.5 Core</option>
                <option value="1">1 Core</option>
                <option value="2">2 Cores</option>
              </select>
            </div>
            <div>
              <label className="block text-sm font-medium text-zinc-400 mb-1">메모리</label>
              <select value={memory} onChange={e => setMemory(e.target.value)}
                className="w-full px-4 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white">
                <option value="256Mi">256 MB</option>
                <option value="512Mi">512 MB</option>
                <option value="1Gi">1 GB</option>
                <option value="2Gi">2 GB</option>
              </select>
            </div>
          </div>
        </div>

        {/* Submit */}
        <button type="submit" disabled={saving}
          className="w-full flex items-center justify-center gap-2 px-6 py-3 bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium rounded-xl transition-colors">
          {saving ? <RefreshCw className="w-5 h-5 animate-spin" /> : <Save className="w-5 h-5" />}
          에이전트 저장
        </button>
      </form>
    </div>
  );
}
