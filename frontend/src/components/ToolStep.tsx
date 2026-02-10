import { useState } from 'react';
import { ChevronRight, Check, AlertCircle, Loader2, Terminal, FileText, FolderOpen, Search, GitBranch, Globe, Code } from 'lucide-react';

interface ToolStepProps {
  toolName: string;
  toolInput?: string;
  toolOutput?: string;
  durationMs?: number;
  isRunning?: boolean;
  isError?: boolean;
}

const TOOL_ICONS: Record<string, React.ReactNode> = {
  shell: <Terminal className="w-3.5 h-3.5" />,
  read_file: <FileText className="w-3.5 h-3.5" />,
  write_file: <FileText className="w-3.5 h-3.5" />,
  list_files: <FolderOpen className="w-3.5 h-3.5" />,
  search: <Search className="w-3.5 h-3.5" />,
  git: <GitBranch className="w-3.5 h-3.5" />,
  web_browse: <Globe className="w-3.5 h-3.5" />,
  python_exec: <Code className="w-3.5 h-3.5" />,
};

const TOOL_LABELS: Record<string, string> = {
  shell: '명령어 실행',
  read_file: '파일 읽기',
  write_file: '파일 쓰기',
  list_files: '파일 목록',
  search: '검색',
  git: 'Git',
  web_browse: '웹 브라우징',
  python_exec: 'Python 실행',
};

function parseToolInput(toolName: string, input: string): string {
  try {
    const parsed = JSON.parse(input);
    switch (toolName) {
      case 'shell': return `$ ${parsed.command}`;
      case 'read_file': return parsed.path;
      case 'write_file': return parsed.path;
      case 'list_files': return parsed.path || '/workspace';
      case 'search': return `"${parsed.pattern}" in ${parsed.path || '/workspace'}`;
      case 'git': return `git ${parsed.command}`;
      case 'web_browse': return parsed.url;
      case 'python_exec': return parsed.code?.split('\n')[0] + (parsed.code?.includes('\n') ? '...' : '');
      default: return input.slice(0, 100);
    }
  } catch {
    return input?.slice(0, 100) || '';
  }
}

export default function ToolStep({ toolName, toolInput, toolOutput, durationMs, isRunning, isError }: ToolStepProps) {
  const [expanded, setExpanded] = useState(false);
  const icon = TOOL_ICONS[toolName] || <Terminal className="w-3.5 h-3.5" />;
  const label = TOOL_LABELS[toolName] || toolName;
  const summary = toolInput ? parseToolInput(toolName, toolInput) : '';

  return (
    <div className="my-1.5">
      <button
        onClick={() => setExpanded(e => !e)}
        className={`w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs transition-colors text-left
          ${isError ? 'bg-red-500/10 border border-red-500/20 hover:bg-red-500/15' :
            isRunning ? 'bg-blue-500/10 border border-blue-500/20' :
            'bg-zinc-800/80 border border-zinc-700/50 hover:bg-zinc-800'}`}
      >
        <ChevronRight className={`w-3 h-3 text-zinc-500 transition-transform flex-shrink-0 ${expanded ? 'rotate-90' : ''}`} />
        <span className={`flex-shrink-0 ${isError ? 'text-red-400' : isRunning ? 'text-blue-400' : 'text-zinc-400'}`}>
          {icon}
        </span>
        <span className={`font-medium flex-shrink-0 ${isError ? 'text-red-300' : 'text-zinc-300'}`}>
          {label}
        </span>
        <span className="text-zinc-500 truncate flex-1 font-mono">{summary}</span>
        <span className="flex-shrink-0 ml-auto">
          {isRunning ? (
            <Loader2 className="w-3.5 h-3.5 text-blue-400 animate-spin" />
          ) : isError ? (
            <AlertCircle className="w-3.5 h-3.5 text-red-400" />
          ) : (
            <span className="flex items-center gap-1 text-zinc-500">
              {durationMs != null && <span>{durationMs < 1000 ? `${durationMs}ms` : `${(durationMs / 1000).toFixed(1)}s`}</span>}
              <Check className="w-3.5 h-3.5 text-green-400" />
            </span>
          )}
        </span>
      </button>

      {expanded && (
        <div className="mt-1 ml-5 space-y-1.5">
          {toolInput && (
            <div className="bg-zinc-900 border border-zinc-800 rounded-lg p-2.5 overflow-x-auto">
              <div className="text-[10px] uppercase text-zinc-500 font-medium mb-1">입력</div>
              <pre className="text-xs text-zinc-300 whitespace-pre-wrap font-mono break-all">{formatJson(toolInput)}</pre>
            </div>
          )}
          {toolOutput && (
            <div className="bg-zinc-900 border border-zinc-800 rounded-lg p-2.5 overflow-x-auto max-h-64 overflow-y-auto">
              <div className="text-[10px] uppercase text-zinc-500 font-medium mb-1">결과</div>
              <pre className={`text-xs whitespace-pre-wrap font-mono break-all ${isError ? 'text-red-300' : 'text-zinc-300'}`}>
                {toolOutput.length > 2000 ? toolOutput.slice(0, 2000) + '\n... (truncated)' : toolOutput}
              </pre>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

function formatJson(input: string): string {
  try {
    return JSON.stringify(JSON.parse(input), null, 2);
  } catch {
    return input;
  }
}
