import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { Box, ExternalLink, RefreshCw, Trash2 } from 'lucide-react';
import { getSandboxes, deleteSandbox, ApiError } from '../api/client';
import { useToast } from '../hooks/useToast';
import type { Sandbox } from '../types';

const statusColors: Record<string, string> = {
  creating: 'bg-yellow-500/10 text-yellow-400',
  running: 'bg-green-500/10 text-green-400',
  stopped: 'bg-zinc-500/10 text-zinc-400',
  owned: 'bg-blue-500/10 text-blue-400',
};

export default function SandboxesPage() {
  const { addToast } = useToast();
  const [sandboxes, setSandboxes] = useState<Sandbox[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    loadSandboxes();
  }, []);

  async function loadSandboxes() {
    setLoading(true);
    try {
      const response = await getSandboxes();
      setSandboxes(response.sandboxes || []);
    } catch (error) {
      const message = error instanceof ApiError ? error.message : '샌드박스 목록을 불러올 수 없습니다.';
      addToast('error', message);
    } finally {
      setLoading(false);
    }
  }

  async function handleDelete(id: string) {
    if (!confirm('이 샌드박스를 삭제하시겠습니까?')) return;
    try {
      await deleteSandbox(id);
      setSandboxes((prev) => prev.filter((s) => s.id !== id));
      addToast('success', '샌드박스가 삭제되었습니다.');
    } catch (error) {
      const message = error instanceof ApiError ? error.message : '샌드박스 삭제에 실패했습니다.';
      addToast('error', message);
    }
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center py-12">
        <RefreshCw className="w-8 h-8 text-zinc-400 animate-spin" />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-white">내 샌드박스</h1>
          <p className="text-zinc-400 mt-1">
            실행 중인 샌드박스를 관리하세요
          </p>
        </div>
        <button
          onClick={loadSandboxes}
          className="p-2 text-zinc-400 hover:text-white hover:bg-zinc-800 rounded-lg transition-colors"
        >
          <RefreshCw className="w-5 h-5" />
        </button>
      </div>

      {sandboxes.length === 0 ? (
        <div className="text-center py-12 bg-zinc-900 border border-zinc-800 rounded-xl">
          <Box className="w-12 h-12 text-zinc-600 mx-auto mb-4" />
          <p className="text-zinc-400">생성된 샌드박스가 없습니다</p>
          <Link
            to="/agents"
            className="inline-block mt-4 px-4 py-2 bg-blue-600 hover:bg-blue-700 text-white rounded-lg transition-colors"
          >
            에이전트 갤러리로 이동
          </Link>
        </div>
      ) : (
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl overflow-hidden">
          <table className="w-full">
            <thead>
              <tr className="border-b border-zinc-800">
                <th className="text-left px-6 py-4 text-sm font-medium text-zinc-400">ID</th>
                <th className="text-left px-6 py-4 text-sm font-medium text-zinc-400">에이전트</th>
                <th className="text-left px-6 py-4 text-sm font-medium text-zinc-400">상태</th>
                <th className="text-left px-6 py-4 text-sm font-medium text-zinc-400">생성일</th>
                <th className="text-right px-6 py-4 text-sm font-medium text-zinc-400">작업</th>
              </tr>
            </thead>
            <tbody>
              {sandboxes.map((sandbox) => (
                <tr key={sandbox.id} className="border-b border-zinc-800 last:border-0">
                  <td className="px-6 py-4">
                    <code className="text-sm text-zinc-300">{sandbox.id.slice(0, 8)}...</code>
                  </td>
                  <td className="px-6 py-4 text-sm text-white">{sandbox.agent_id}</td>
                  <td className="px-6 py-4">
                    <span className={`px-2 py-1 text-xs font-medium rounded ${statusColors[sandbox.status] || statusColors.stopped}`}>
                      {sandbox.status}
                    </span>
                  </td>
                  <td className="px-6 py-4 text-sm text-zinc-400">
                    {new Date(sandbox.created_at).toLocaleString('ko-KR')}
                  </td>
                  <td className="px-6 py-4">
                    <div className="flex items-center justify-end gap-2">
                      <Link
                        to={`/sandboxes/${sandbox.id}`}
                        className="p-2 text-zinc-400 hover:text-white hover:bg-zinc-800 rounded-lg transition-colors"
                      >
                        <ExternalLink className="w-4 h-4" />
                      </Link>
                      <button
                        onClick={() => handleDelete(sandbox.id)}
                        className="p-2 text-zinc-400 hover:text-red-400 hover:bg-red-500/10 rounded-lg transition-colors"
                      >
                        <Trash2 className="w-4 h-4" />
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
