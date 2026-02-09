import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, Box, Terminal, Zap } from 'lucide-react';
import { getAgents, getSandboxes } from '../api/client';

export default function HomePage() {
  const [stats, setStats] = useState({ agents: 0, sandboxes: 0, running: 0 });

  useEffect(() => {
    async function loadStats() {
      try {
        const [agentsRes, sandboxesRes] = await Promise.all([
          getAgents(),
          getSandboxes(),
        ]);
        setStats({
          agents: agentsRes.count,
          sandboxes: sandboxesRes.count,
          running: sandboxesRes.sandboxes?.filter(s => s.status === 'running').length || 0,
        });
      } catch (error) {
        console.error('Failed to load stats:', error);
      }
    }
    loadStats();
  }, []);

  return (
    <div className="space-y-8">
      {/* Hero */}
      <div className="text-center py-12">
        <h1 className="text-4xl font-bold text-white mb-4">
          Agent Sandbox Platform
        </h1>
        <p className="text-xl text-zinc-400 max-w-2xl mx-auto">
          안전한 샌드박스 환경에서 AI 에이전트를 테스트하고 실행하세요.
          마음에 드는 에이전트는 점유하여 자신의 것으로 사용할 수 있습니다.
        </p>
      </div>

      {/* Stats */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-6">
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6">
          <div className="flex items-center gap-4">
            <div className="p-3 bg-blue-500/10 rounded-lg">
              <Zap className="w-6 h-6 text-blue-500" />
            </div>
            <div>
              <p className="text-3xl font-bold text-white">{stats.agents}</p>
              <p className="text-sm text-zinc-400">사용 가능한 에이전트</p>
            </div>
          </div>
        </div>
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6">
          <div className="flex items-center gap-4">
            <div className="p-3 bg-green-500/10 rounded-lg">
              <Box className="w-6 h-6 text-green-500" />
            </div>
            <div>
              <p className="text-3xl font-bold text-white">{stats.sandboxes}</p>
              <p className="text-sm text-zinc-400">생성된 샌드박스</p>
            </div>
          </div>
        </div>
        <div className="bg-zinc-900 border border-zinc-800 rounded-xl p-6">
          <div className="flex items-center gap-4">
            <div className="p-3 bg-purple-500/10 rounded-lg">
              <Terminal className="w-6 h-6 text-purple-500" />
            </div>
            <div>
              <p className="text-3xl font-bold text-white">{stats.running}</p>
              <p className="text-sm text-zinc-400">실행 중인 샌드박스</p>
            </div>
          </div>
        </div>
      </div>

      {/* Quick actions */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
        <Link
          to="/agents"
          className="bg-zinc-900 border border-zinc-800 rounded-xl p-6 hover:border-zinc-700 transition-colors group"
        >
          <h2 className="text-xl font-semibold text-white mb-2">에이전트 갤러리</h2>
          <p className="text-zinc-400 mb-4">
            다양한 AI 에이전트 템플릿을 탐색하고 원하는 에이전트로 샌드박스를 생성하세요.
          </p>
          <div className="flex items-center text-blue-500 group-hover:gap-2 transition-all">
            <span>에이전트 보기</span>
            <ArrowRight className="w-4 h-4 ml-1" />
          </div>
        </Link>
        <Link
          to="/sandboxes"
          className="bg-zinc-900 border border-zinc-800 rounded-xl p-6 hover:border-zinc-700 transition-colors group"
        >
          <h2 className="text-xl font-semibold text-white mb-2">내 샌드박스</h2>
          <p className="text-zinc-400 mb-4">
            실행 중인 샌드박스를 관리하고 작업을 모니터링하세요.
          </p>
          <div className="flex items-center text-blue-500 group-hover:gap-2 transition-all">
            <span>샌드박스 보기</span>
            <ArrowRight className="w-4 h-4 ml-1" />
          </div>
        </Link>
      </div>
    </div>
  );
}
