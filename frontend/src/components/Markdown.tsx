import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter';
import { oneDark } from 'react-syntax-highlighter/dist/esm/styles/prism';

interface MarkdownProps {
  content: string;
  className?: string;
}

export default function Markdown({ content, className = '' }: MarkdownProps) {
  return (
    <div className={`prose prose-sm prose-invert max-w-none ${className}`}>
    <ReactMarkdown
      remarkPlugins={[remarkGfm]}
      components={{
        code({ className: codeClass, children, ...props }) {
          const match = /language-(\w+)/.exec(codeClass || '');
          const code = String(children).replace(/\n$/, '');
          // Inline code
          if (!match && !code.includes('\n')) {
            return (
              <code className="bg-zinc-700/60 text-zinc-200 px-1.5 py-0.5 rounded text-xs font-mono" {...props}>
                {children}
              </code>
            );
          }
          // Code block
          return (
            <SyntaxHighlighter
              style={oneDark}
              language={match?.[1] || 'text'}
              PreTag="div"
              customStyle={{
                margin: '0.5rem 0',
                borderRadius: '0.5rem',
                fontSize: '0.75rem',
                padding: '0.75rem',
              }}
            >
              {code}
            </SyntaxHighlighter>
          );
        },
        p({ children }) {
          return <p className="mb-2 last:mb-0 leading-relaxed">{children}</p>;
        },
        ul({ children }) {
          return <ul className="list-disc pl-4 mb-2 space-y-1">{children}</ul>;
        },
        ol({ children }) {
          return <ol className="list-decimal pl-4 mb-2 space-y-1">{children}</ol>;
        },
        li({ children }) {
          return <li className="text-zinc-300">{children}</li>;
        },
        h1({ children }) {
          return <h1 className="text-lg font-bold text-white mt-3 mb-1">{children}</h1>;
        },
        h2({ children }) {
          return <h2 className="text-base font-bold text-white mt-2 mb-1">{children}</h2>;
        },
        h3({ children }) {
          return <h3 className="text-sm font-bold text-white mt-2 mb-1">{children}</h3>;
        },
        table({ children }) {
          return (
            <div className="overflow-x-auto my-2">
              <table className="min-w-full text-xs border border-zinc-700">{children}</table>
            </div>
          );
        },
        th({ children }) {
          return <th className="bg-zinc-800 px-3 py-1.5 text-left text-zinc-300 border border-zinc-700">{children}</th>;
        },
        td({ children }) {
          return <td className="px-3 py-1.5 border border-zinc-700 text-zinc-400">{children}</td>;
        },
      }}
    >
      {content}
    </ReactMarkdown>
    </div>
  );
}
