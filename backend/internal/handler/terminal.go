package handler

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"strings"
	"sync"

	"github.com/agent-sandbox/platform/internal/sandbox"
	"github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"k8s.io/client-go/tools/remotecommand"
)

// TerminalHandler handles WebSocket terminal connections to sandbox pods
type TerminalHandler struct {
	manager *sandbox.Manager
}

// NewTerminalHandler creates a new terminal handler
func NewTerminalHandler(manager *sandbox.Manager) *TerminalHandler {
	return &TerminalHandler{manager: manager}
}

// UpgradeCheck is a middleware that checks if the request is a WebSocket upgrade
func (h *TerminalHandler) UpgradeCheck(c *fiber.Ctx) error {
	if websocket.IsWebSocketUpgrade(c) {
		c.Locals("sandboxID", strings.Clone(c.Params("id")))
		return c.Next()
	}
	return fiber.ErrUpgradeRequired
}

// HandleTerminal handles the WebSocket connection for an interactive terminal session.
// Protocol:
//   - Text messages from client -> stdin of the pod shell
//   - Binary messages from client -> resize events (JSON: {"cols": N, "rows": N})
//   - Text messages to client <- stdout/stderr of the pod shell
func (h *TerminalHandler) HandleTerminal() fiber.Handler {
	return websocket.New(func(c *websocket.Conn) {
		sandboxID, ok := c.Locals("sandboxID").(string)
		if !ok || sandboxID == "" {
			log.Println("[Terminal] missing sandboxID")
			return
		}

		log.Printf("[Terminal] New session for sandbox %s", sandboxID)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		// --- Pipes: WebSocket <-> K8s exec ---
		// stdinReader: K8s exec reads from here
		// stdinWriter: We write user input here
		stdinReader, stdinWriter := io.Pipe()

		// termSizeQueue handles terminal resize events from the client
		tszQueue := &termSizeQueue{
			resizeChan: make(chan remotecommand.TerminalSize, 1),
		}
		// Send initial size
		tszQueue.resizeChan <- remotecommand.TerminalSize{Width: 120, Height: 40}

		// wsWriter is a thread-safe writer that sends data back through the WebSocket
		wsWriter := &wsOutputWriter{conn: c}

		// Track when exec session ends
		var wg sync.WaitGroup
		wg.Add(1)

		// Start K8s exec in a goroutine
		go func() {
			defer wg.Done()
			err := h.manager.ExecInteractive(ctx, sandboxID, stdinReader, wsWriter, wsWriter, tszQueue)
			if err != nil {
				log.Printf("[Terminal] exec ended: %v", err)
			}
			// Close the WebSocket when exec ends
			c.WriteMessage(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, "session ended"))
		}()

		// Read messages from WebSocket and forward to stdin
		for {
			msgType, msg, err := c.ReadMessage()
			if err != nil {
				log.Printf("[Terminal] WebSocket read error: %v", err)
				break
			}

			switch msgType {
			case websocket.TextMessage:
				// User typed something -> forward to pod stdin
				if _, err := stdinWriter.Write(msg); err != nil {
					log.Printf("[Terminal] stdin write error: %v", err)
				}
			case websocket.BinaryMessage:
				// Resize event
				var size struct {
					Cols uint16 `json:"cols"`
					Rows uint16 `json:"rows"`
				}
				if json.Unmarshal(msg, &size) == nil && size.Cols > 0 && size.Rows > 0 {
					tszQueue.resizeChan <- remotecommand.TerminalSize{
						Width:  size.Cols,
						Height: size.Rows,
					}
				}
			}
		}

		// Client disconnected - clean up
		cancel()
		stdinWriter.Close()
		wg.Wait()
		log.Printf("[Terminal] Session ended for sandbox %s", sandboxID)
	})
}

// --- Helper types ---

// termSizeQueue implements remotecommand.TerminalSizeQueue
type termSizeQueue struct {
	resizeChan chan remotecommand.TerminalSize
}

func (t *termSizeQueue) Next() *remotecommand.TerminalSize {
	size, ok := <-t.resizeChan
	if !ok {
		return nil
	}
	return &size
}

// wsOutputWriter writes pod output back to the WebSocket connection (thread-safe)
type wsOutputWriter struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (w *wsOutputWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	err := w.conn.WriteMessage(websocket.TextMessage, p)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}
