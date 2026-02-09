package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/agent-sandbox/platform/internal/sandbox"
	"github.com/tmc/langchaingo/tools"
)

// SandboxTool wraps sandbox execution into a langchaingo tools.Tool interface
type SandboxTool struct {
	toolName    string
	description string
	sandboxID   string
	sandboxMgr  *sandbox.Manager
	execFn      func(ctx context.Context, mgr *sandbox.Manager, sandboxID string, args map[string]interface{}) (string, error)
}

var _ tools.Tool = (*SandboxTool)(nil)

func (t *SandboxTool) Name() string        { return t.toolName }
func (t *SandboxTool) Description() string  { return t.description }

func (t *SandboxTool) Call(ctx context.Context, input string) (string, error) {
	var args map[string]interface{}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		args = map[string]interface{}{"input": input}
	}
	result, err := t.execFn(ctx, t.sandboxMgr, t.sandboxID, args)
	if err != nil {
		return fmt.Sprintf("Error: %v", err), nil
	}
	return result, nil
}

// CreateSandboxToolSet creates a set of tools bound to a specific sandbox pod
func CreateSandboxToolSet(sandboxID string, mgr *sandbox.Manager, toolNames []string) []tools.Tool {
	var result []tools.Tool
	for _, name := range toolNames {
		tool := createSandboxTool(name, sandboxID, mgr)
		if tool != nil {
			result = append(result, tool)
		}
	}
	return result
}

func createSandboxTool(name, sandboxID string, mgr *sandbox.Manager) *SandboxTool {
	switch name {
	case "shell":
		return &SandboxTool{
			toolName:    "shell",
			description: "Execute a shell command. Input: {\"command\": \"ls -la\"}",
			sandboxID:   sandboxID,
			sandboxMgr:  mgr,
			execFn: func(ctx context.Context, m *sandbox.Manager, id string, args map[string]interface{}) (string, error) {
				cmd, _ := args["command"].(string)
				if cmd == "" {
					return "", fmt.Errorf("command is required")
				}
				return m.ExecInSandbox(ctx, id, []string{"sh", "-c", cmd})
			},
		}
	case "read_file":
		return &SandboxTool{
			toolName:    "read_file",
			description: "Read file contents. Input: {\"path\": \"src/main.go\"}",
			sandboxID:   sandboxID,
			sandboxMgr:  mgr,
			execFn: func(ctx context.Context, m *sandbox.Manager, id string, args map[string]interface{}) (string, error) {
				path, _ := args["path"].(string)
				if path == "" {
					return "", fmt.Errorf("path is required")
				}
				return m.ExecInSandbox(ctx, id, []string{"cat", path})
			},
		}
	case "write_file":
		return &SandboxTool{
			toolName:    "write_file",
			description: "Write content to a file. Input: {\"path\": \"file.txt\", \"content\": \"hello\"}",
			sandboxID:   sandboxID,
			sandboxMgr:  mgr,
			execFn: func(ctx context.Context, m *sandbox.Manager, id string, args map[string]interface{}) (string, error) {
				path, _ := args["path"].(string)
				content, _ := args["content"].(string)
				if path == "" || content == "" {
					return "", fmt.Errorf("path and content are required")
				}
				// Create directory first, then write via base64 pipe (no shell interpolation of path)
				idx := strings.LastIndex(path, "/")
				if idx > 0 {
					m.ExecInSandbox(ctx, id, []string{"mkdir", "-p", path[:idx]})
				}
				encoded := base64.StdEncoding.EncodeToString([]byte(content))
				// Use printf + base64 via separate args to avoid shell injection
				return m.ExecInSandbox(ctx, id, []string{"sh", "-c", "printf '%s' \"$1\" | base64 -d > \"$2\"", "_", encoded, path})
			},
		}
	case "list_files":
		return &SandboxTool{
			toolName:    "list_files",
			description: "List files in a directory. Input: {\"path\": \".\"}",
			sandboxID:   sandboxID,
			sandboxMgr:  mgr,
			execFn: func(ctx context.Context, m *sandbox.Manager, id string, args map[string]interface{}) (string, error) {
				path, _ := args["path"].(string)
				if path == "" {
					path = "."
				}
				return m.ExecInSandbox(ctx, id, []string{"ls", "-la", path})
			},
		}
	case "search":
		return &SandboxTool{
			toolName:    "search",
			description: "Search for text pattern in files. Input: {\"pattern\": \"TODO\", \"path\": \".\"}",
			sandboxID:   sandboxID,
			sandboxMgr:  mgr,
			execFn: func(ctx context.Context, m *sandbox.Manager, id string, args map[string]interface{}) (string, error) {
				pattern, _ := args["pattern"].(string)
				path, _ := args["path"].(string)
				if pattern == "" {
					return "", fmt.Errorf("pattern is required")
				}
				if path == "" {
					path = "."
				}
				return m.ExecInSandbox(ctx, id, []string{"grep", "-rn", pattern, path})
			},
		}
	case "git":
		return &SandboxTool{
			toolName:    "git",
			description: "Execute git commands. Input: {\"command\": \"status\"}",
			sandboxID:   sandboxID,
			sandboxMgr:  mgr,
			execFn: func(ctx context.Context, m *sandbox.Manager, id string, args map[string]interface{}) (string, error) {
				cmd, _ := args["command"].(string)
				if cmd == "" {
					return "", fmt.Errorf("command is required")
				}
				// Split command into args to avoid shell injection
				gitArgs := append([]string{"git"}, strings.Fields(cmd)...)
				return m.ExecInSandbox(ctx, id, gitArgs)
			},
		}
	case "web_browse":
		return &SandboxTool{
			toolName:    "web_browse",
			description: "Fetch content from a URL. Input: {\"url\": \"https://example.com\"}",
			sandboxID:   sandboxID,
			sandboxMgr:  mgr,
			execFn: func(ctx context.Context, m *sandbox.Manager, id string, args map[string]interface{}) (string, error) {
				url, _ := args["url"].(string)
				if url == "" {
					return "", fmt.Errorf("url is required")
				}
				return m.ExecInSandbox(ctx, id, []string{"curl", "-sL", "--max-time", "30", url})
			},
		}
	case "python_exec":
		return &SandboxTool{
			toolName:    "python_exec",
			description: "Execute Python code. Input: {\"code\": \"print('hello')\"}",
			sandboxID:   sandboxID,
			sandboxMgr:  mgr,
			execFn: func(ctx context.Context, m *sandbox.Manager, id string, args map[string]interface{}) (string, error) {
				code, _ := args["code"].(string)
				if code == "" {
					return "", fmt.Errorf("code is required")
				}
				return m.ExecInSandbox(ctx, id, []string{"python3", "-c", code})
			},
		}
	default:
		return nil
	}
}
