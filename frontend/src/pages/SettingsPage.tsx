import { useEffect, useState } from 'react';
import { Key, Plus, Trash2, RefreshCw } from 'lucide-react';
import { getAPIKeys, registerAPIKey, deleteAPIKey, ApiError } from '../api/client';
import { useToast } from '../hooks/useToast';
import type { UserAPIKey } from '../types';

export default function SettingsPage() {
  const { addToast } = useToast();
  const [keys, setKeys] = useState<UserAPIKey[]>([]);
  const [loading, setLoading] = useState(true);
  const [showForm, setShowForm] = useState(false);
  const [provider, setProvider] = useState('anthropic');
  const [apiKey, setApiKey] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => { loadKeys(); }, []);

  async function loadKeys() {
    setLoading(true);
    try {
      const res = await getAPIKeys();
      setKeys(res.api_keys || []);
    } catch { /* ignore */ } finally {
      setLoading(false);
    }
  }

  async function handleRegister(e: React.FormEvent) {
    e.preventDefault();
    if (!apiKey.trim()) return;
    setSubmitting(true);
    try {
      const key = await registerAPIKey(provider, apiKey);
      setKeys(prev => [key, ...prev]);
      setApiKey('');
      setShowForm(false);
      addToast('success', 'API 키가 등록되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '키 등록에 실패했습니다.');
    } finally {
      setSubmitting(false);
    }
  }

  async function handleDelete(id: string) {
    if (!confirm('이 API 키를 삭제하시겠습니까?')) return;
    try {
      await deleteAPIKey(id);
      setKeys(prev => prev.filter(k => k.id !== id));
      addToast('success', 'API 키가 삭제되었습니다.');
    } catch (error) {
      addToast('error', error instanceof ApiError ? error.message : '키 삭제에 실패했습니다.');
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <h1 className="text-2xl font-bold text-white">설정</h1>
      </div>

      {/* API Key Management */}
      <div className="bg-zinc-900 border border-zinc-800 rounded-xl overflow-hidden">
        <div className="px-6 py-4 border-b border-zinc-800 flex items-center justify-between">
          <div className="flex items-center gap-3">
            <Key className="w-5 h-5 text-blue-400" />
            <h2 className="text-lg font-semibold text-white">API 키 관리</h2>
          </div>
          <button onClick={() => setShowForm(!showForm)}
            className="flex items-center gap-2 px-3 py-2 bg-blue-600 hover:bg-blue-700 text-white text-sm rounded-lg">
            <Plus className="w-4 h-4" />키 등록
          </button>
        </div>

        {/* Register form */}
        {showForm && (
          <form onSubmit={handleRegister} className="p-6 border-b border-zinc-800 bg-zinc-800/30">
            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              <div>
                <label className="block text-sm font-medium text-zinc-400 mb-1">Provider</label>
                <select value={provider} onChange={e => setProvider(e.target.value)}
                  className="w-full px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white">
                  <option value="anthropic">Anthropic</option>
                  <option value="openai">OpenAI</option>
                </select>
              </div>
              <div className="md:col-span-2">
                <label className="block text-sm font-medium text-zinc-400 mb-1">API Key</label>
                <div className="flex gap-2">
                  <input type="password" value={apiKey} onChange={e => setApiKey(e.target.value)}
                    placeholder="sk-ant-..." className="flex-1 px-3 py-2 bg-zinc-800 border border-zinc-700 rounded-lg text-white placeholder-zinc-500 focus:outline-none focus:border-blue-500" />
                  <button type="submit" disabled={submitting || !apiKey.trim()}
                    className="px-4 py-2 bg-green-600 hover:bg-green-700 disabled:opacity-50 text-white rounded-lg text-sm">
                    {submitting ? <RefreshCw className="w-4 h-4 animate-spin" /> : '등록'}
                  </button>
                </div>
              </div>
            </div>
            <p className="mt-3 text-xs text-zinc-500">API 키는 AES-256-GCM으로 암호화되어 저장됩니다. 전체 키는 서버에서도 조회할 수 없습니다.</p>
          </form>
        )}

        {/* Key list */}
        {loading ? (
          <div className="p-8 text-center"><RefreshCw className="w-6 h-6 text-zinc-400 animate-spin mx-auto" /></div>
        ) : keys.length === 0 ? (
          <div className="p-8 text-center">
            <Key className="w-8 h-8 text-zinc-600 mx-auto mb-2" />
            <p className="text-zinc-400">등록된 API 키가 없습니다</p>
            <p className="text-sm text-zinc-500 mt-1">LLM 사용을 위해 API 키를 등록해주세요</p>
          </div>
        ) : (
          <div className="divide-y divide-zinc-800">
            {keys.map(key => (
              <div key={key.id} className="px-6 py-4 flex items-center justify-between">
                <div className="flex items-center gap-4">
                  <div className={`w-2 h-2 rounded-full ${key.is_valid ? 'bg-green-400' : 'bg-red-400'}`} />
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-white capitalize">{key.provider}</span>
                      <code className="text-sm text-zinc-400">{key.key_hint}</code>
                    </div>
                    <p className="text-xs text-zinc-500 mt-0.5">{new Date(key.created_at).toLocaleString('ko-KR')}</p>
                  </div>
                </div>
                <button onClick={() => handleDelete(key.id)}
                  className="p-2 text-zinc-400 hover:text-red-400 hover:bg-zinc-800 rounded-lg">
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
