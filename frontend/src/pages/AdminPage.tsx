import { useEffect, useState } from 'react';
import { DollarSign, Plus, RefreshCw, Trash2 } from 'lucide-react';
import { getAdminModels, addModel, updateModelPricing, disableModel, ApiError } from '../api/client';
import { useToast } from '../hooks/useToast';
import type { ModelPricing } from '../types';

export default function AdminPage() {
  const { addToast } = useToast();
  const [models, setModels] = useState<ModelPricing[]>([]);
  const [loading, setLoading] = useState(true);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState({ provider: 'anthropic', model_name: '', display_name: '', input_per_1m_tokens: 0, output_per_1m_tokens: 0 });
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editInput, setEditInput] = useState(0);
  const [editOutput, setEditOutput] = useState(0);

  useEffect(() => { loadModels(); }, []);

  async function loadModels() {
    setLoading(true);
    try {
      const res = await getAdminModels();
      setModels(res.models || []);
    } catch { /* ignore */ } finally {
      setLoading(false);
    }
  }

  async function handleAdd(e: React.FormEvent) {
    e.preventDefault();
    try {
      const model = await addModel(form);
      setModels(prev => [...prev, model]);
      setForm({ provider: 'anthropic', model_name: '', display_name: '', input_per_1m_tokens: 0, output_per_1m_tokens: 0 });
      setShowForm(false);
      addToast('success', '모델이 추가되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '모델 추가에 실패했습니다.');
    }
  }

  async function handleUpdate(id: string) {
    try {
      await updateModelPricing(id, editInput, editOutput);
      setModels(prev => prev.map(m => m.id === id ? { ...m, input_per_1m_tokens: editInput, output_per_1m_tokens: editOutput } : m));
      setEditingId(null);
      addToast('success', '가격이 업데이트되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '업데이트에 실패했습니다.');
    }
  }

  async function handleDisable(id: string) {
    if (!confirm('이 모델을 비활성화하시겠습니까?')) return;
    try {
      await disableModel(id);
      setModels(prev => prev.map(m => m.id === id ? { ...m, is_active: false } : m));
      addToast('success', '모델이 비활성화되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '비활성화에 실패했습니다.');
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <h1 className="text-2xl font-bold text-white">관리자</h1>
      </div>

      {/* Model Pricing Management */}
      <div className="bg-zinc-900 border border-zinc-800 rounded-xl overflow-hidden">
        <div className="px-6 py-4 border-b border-zinc-800 flex items-center justify-between">
          <div className="flex items-center gap-3">
            <DollarSign className="w-5 h-5 text-green-400" />
            <h2 className="text-lg font-semibold text-white">모델 가격 관리</h2>
          </div>
          <button onClick={() => setShowForm(!showForm)}
            className="flex items-center gap-2 px-3 py-2 bg-blue-600 hover:bg-blue-700 text-white text-sm rounded-lg">
            <Plus className="w-4 h-4" />모델 추가
          </button>
        </div>

        {/* Add form */}
        {showForm && (
          <form onSubmit={handleAdd} className="p-6 border-b border-zinc-800 bg-zinc-800/30 space-y-4">
            <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
              <div>
                <label className="block text-sm text-zinc-400 mb-1">Provider</label>
                <select value={form.provider} onChange={e => setForm({ ...form, provider: e.target.value })}
                  className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white text-sm">
                  <option value="anthropic">Anthropic</option>
                  <option value="openai">OpenAI</option>
                </select>
              </div>
              <div>
                <label className="block text-sm text-zinc-400 mb-1">모델 ID</label>
                <input value={form.model_name} onChange={e => setForm({ ...form, model_name: e.target.value })}
                  placeholder="claude-opus-4-6" className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white text-sm placeholder-zinc-500" />
              </div>
              <div>
                <label className="block text-sm text-zinc-400 mb-1">표시 이름</label>
                <input value={form.display_name} onChange={e => setForm({ ...form, display_name: e.target.value })}
                  placeholder="Claude Opus 4.6" className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white text-sm placeholder-zinc-500" />
              </div>
              <div className="flex items-end"><button type="submit" className="w-full px-3 py-2 bg-green-600 hover:bg-green-700 text-white text-sm rounded-lg">추가</button></div>
            </div>
            <div className="grid grid-cols-2 gap-4">
              <div>
                <label className="block text-sm text-zinc-400 mb-1">입력 가격 ($/1M tokens)</label>
                <input type="number" step="0.01" value={form.input_per_1m_tokens} onChange={e => setForm({ ...form, input_per_1m_tokens: Number(e.target.value) })}
                  className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white text-sm" />
              </div>
              <div>
                <label className="block text-sm text-zinc-400 mb-1">출력 가격 ($/1M tokens)</label>
                <input type="number" step="0.01" value={form.output_per_1m_tokens} onChange={e => setForm({ ...form, output_per_1m_tokens: Number(e.target.value) })}
                  className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white text-sm" />
              </div>
            </div>
          </form>
        )}

        {/* Model table */}
        {loading ? (
          <div className="p-8 text-center"><RefreshCw className="w-6 h-6 text-zinc-400 animate-spin mx-auto" /></div>
        ) : models.length === 0 ? (
          <div className="p-8 text-center"><p className="text-zinc-400">등록된 모델이 없습니다</p></div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full">
              <thead>
                <tr className="text-left text-sm text-zinc-400 border-b border-zinc-800">
                  <th className="px-6 py-3">상태</th>
                  <th className="px-6 py-3">Provider</th>
                  <th className="px-6 py-3">모델</th>
                  <th className="px-6 py-3">입력 ($/1M)</th>
                  <th className="px-6 py-3">출력 ($/1M)</th>
                  <th className="px-6 py-3">작업</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-800">
                {models.map(m => (
                  <tr key={m.id} className={`${!m.is_active ? 'opacity-50' : ''}`}>
                    <td className="px-6 py-3"><span className={`w-2 h-2 rounded-full inline-block ${m.is_active ? 'bg-green-400' : 'bg-red-400'}`} /></td>
                    <td className="px-6 py-3 text-sm text-white capitalize">{m.provider}</td>
                    <td className="px-6 py-3"><span className="text-sm text-white">{m.display_name || m.model_name}</span><br /><code className="text-xs text-zinc-500">{m.model_name}</code></td>
                    <td className="px-6 py-3">
                      {editingId === m.id ? (
                        <input type="number" step="0.01" value={editInput} onChange={e => setEditInput(Number(e.target.value))}
                          className="w-24 px-2 py-1 bg-zinc-800 border border-zinc-600 rounded text-sm text-white" />
                      ) : <span className="text-sm text-white">${m.input_per_1m_tokens}</span>}
                    </td>
                    <td className="px-6 py-3">
                      {editingId === m.id ? (
                        <input type="number" step="0.01" value={editOutput} onChange={e => setEditOutput(Number(e.target.value))}
                          className="w-24 px-2 py-1 bg-zinc-800 border border-zinc-600 rounded text-sm text-white" />
                      ) : <span className="text-sm text-white">${m.output_per_1m_tokens}</span>}
                    </td>
                    <td className="px-6 py-3">
                      <div className="flex items-center gap-2">
                        {editingId === m.id ? (
                          <>
                            <button onClick={() => handleUpdate(m.id)} className="px-2 py-1 bg-green-600 hover:bg-green-700 text-white text-xs rounded">저장</button>
                            <button onClick={() => setEditingId(null)} className="px-2 py-1 bg-zinc-700 hover:bg-zinc-600 text-white text-xs rounded">취소</button>
                          </>
                        ) : (
                          <>
                            <button onClick={() => { setEditingId(m.id); setEditInput(m.input_per_1m_tokens); setEditOutput(m.output_per_1m_tokens); }}
                              className="px-2 py-1 text-zinc-400 hover:text-white text-xs">수정</button>
                            {m.is_active && <button onClick={() => handleDisable(m.id)} className="p-1 text-zinc-400 hover:text-red-400"><Trash2 className="w-3.5 h-3.5" /></button>}
                          </>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
