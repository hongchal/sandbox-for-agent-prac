import { useEffect, useRef, useCallback } from 'react';
import { Terminal as XTerm } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import '@xterm/xterm/css/xterm.css';

interface TerminalProps {
  sandboxId: string;
  isActive: boolean; // only connect when the tab is visible
}

export default function Terminal({ sandboxId, isActive }: TerminalProps) {
  const termRef = useRef<HTMLDivElement>(null);
  const xtermRef = useRef<XTerm | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const fitAddonRef = useRef<FitAddon | null>(null);

  const connect = useCallback(() => {
    if (!termRef.current || !isActive) return;

    // Create xterm instance
    const term = new XTerm({
      cursorBlink: true,
      fontSize: 14,
      fontFamily: 'Menlo, Monaco, "Courier New", monospace',
      theme: {
        background: '#1e1e2e',
        foreground: '#cdd6f4',
        cursor: '#f5e0dc',
        selectionBackground: '#585b70',
        black: '#45475a',
        red: '#f38ba8',
        green: '#a6e3a1',
        yellow: '#f9e2af',
        blue: '#89b4fa',
        magenta: '#f5c2e7',
        cyan: '#94e2d5',
        white: '#bac2de',
      },
    });

    const fitAddon = new FitAddon();
    const webLinksAddon = new WebLinksAddon();
    term.loadAddon(fitAddon);
    term.loadAddon(webLinksAddon);
    term.open(termRef.current);
    fitAddon.fit();

    xtermRef.current = term;
    fitAddonRef.current = fitAddon;

    term.writeln('\x1b[1;34m--- Connecting to sandbox terminal ---\x1b[0m');

    // Build WebSocket URL
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${window.location.host}/api/v1/sandboxes/${sandboxId}/terminal`;

    const ws = new WebSocket(wsUrl);
    wsRef.current = ws;

    ws.onopen = () => {
      term.writeln('\x1b[1;32m--- Connected ---\x1b[0m\r\n');
      // Send initial terminal size
      const size = JSON.stringify({ cols: term.cols, rows: term.rows });
      ws.send(new Blob([size])); // binary message for resize
    };

    ws.onmessage = (event) => {
      // Data from pod stdout/stderr -> write to terminal display
      if (typeof event.data === 'string') {
        term.write(event.data);
      } else if (event.data instanceof Blob) {
        event.data.text().then((text) => term.write(text));
      }
    };

    ws.onclose = () => {
      term.writeln('\r\n\x1b[1;31m--- Disconnected ---\x1b[0m');
    };

    ws.onerror = () => {
      term.writeln('\r\n\x1b[1;31m--- Connection error ---\x1b[0m');
    };

    // Forward user keystrokes to WebSocket -> pod stdin
    term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(data); // text message for stdin
      }
    });

    // Handle terminal resize -> send to backend
    term.onResize(({ cols, rows }) => {
      if (ws.readyState === WebSocket.OPEN) {
        const size = JSON.stringify({ cols, rows });
        ws.send(new Blob([size])); // binary message for resize
      }
    });

    // Observe container resize to auto-fit terminal
    const resizeObserver = new ResizeObserver(() => {
      try {
        fitAddon.fit();
      } catch {
        // ignore fit errors during teardown
      }
    });
    resizeObserver.observe(termRef.current);

    return () => {
      resizeObserver.disconnect();
      ws.close();
      term.dispose();
      xtermRef.current = null;
      wsRef.current = null;
      fitAddonRef.current = null;
    };
  }, [sandboxId, isActive]);

  useEffect(() => {
    const cleanup = connect();
    return () => cleanup?.();
  }, [connect]);

  return (
    <div
      ref={termRef}
      style={{
        width: '100%',
        height: '100%',
        minHeight: '300px',
        backgroundColor: '#1e1e2e',
        borderRadius: '8px',
        padding: '4px',
      }}
    />
  );
}
