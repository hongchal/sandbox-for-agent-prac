package worker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LocalTool executes commands directly on the local filesystem using os/exec.
// This is designed to run INSIDE the sandbox pod, not remotely via ExecInPod.
type LocalTool struct {
	name        string
	description string
	workDir     string
}

func (t *LocalTool) Name() string        { return t.name }
func (t *LocalTool) Description() string { return t.description }

// Call parses the JSON input and executes the tool locally.
func (t *LocalTool) Call(ctx context.Context, input string) (string, error) {
	switch t.name {
	case "shell":
		return t.execShell(ctx, input)
	case "read_file":
		return t.execReadFile(input)
	case "write_file":
		return t.execWriteFile(input)
	case "list_files":
		return t.execListFiles(input)
	case "search":
		return t.execSearch(ctx, input)
	case "git":
		return t.execGit(ctx, input)
	case "web_browse":
		return t.execWebBrowse(ctx, input)
	case "python_exec":
		return t.execPythonExec(ctx, input)
	default:
		return "", fmt.Errorf("unknown tool: %s", t.name)
	}
}

// --- Tool implementations ---

func (t *LocalTool) execShell(ctx context.Context, input string) (string, error) {
	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", fmt.Errorf("invalid input: %w", err)
	}
	return runCommand(ctx, t.workDir, "sh", "-c", args.Command)
}

func (t *LocalTool) execReadFile(input string) (string, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", fmt.Errorf("invalid input: %w", err)
	}
	path := t.resolvePath(args.Path)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read file: %w", err)
	}
	return string(data), nil
}

func (t *LocalTool) execWriteFile(input string) (string, error) {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", fmt.Errorf("invalid input: %w", err)
	}
	path := t.resolvePath(args.Path)
	// Ensure parent directory exists
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", fmt.Errorf("failed to create directory: %w", err)
	}
	// Handle base64-encoded content (for binary files)
	content := args.Content
	if decoded, err := base64.StdEncoding.DecodeString(content); err == nil && len(decoded) > 0 && !isPrintable(content) {
		if err := os.WriteFile(path, decoded, 0644); err != nil {
			return "", fmt.Errorf("failed to write file: %w", err)
		}
	} else {
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			return "", fmt.Errorf("failed to write file: %w", err)
		}
	}
	return fmt.Sprintf("File written: %s (%d bytes)", args.Path, len(content)), nil
}

func (t *LocalTool) execListFiles(input string) (string, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		args.Path = "."
	}
	if args.Path == "" {
		args.Path = "."
	}
	path := t.resolvePath(args.Path)
	entries, err := os.ReadDir(path)
	if err != nil {
		return "", fmt.Errorf("failed to list directory: %w", err)
	}
	var lines []string
	for _, entry := range entries {
		info, _ := entry.Info()
		if info != nil {
			lines = append(lines, fmt.Sprintf("%s %8d %s %s",
				info.Mode(), info.Size(), info.ModTime().Format("Jan 02 15:04"), entry.Name()))
		} else {
			lines = append(lines, entry.Name())
		}
	}
	return strings.Join(lines, "\n"), nil
}

func (t *LocalTool) execSearch(ctx context.Context, input string) (string, error) {
	var args struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
	}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", fmt.Errorf("invalid input: %w", err)
	}
	searchPath := t.workDir
	if args.Path != "" {
		searchPath = t.resolvePath(args.Path)
	}
	return runCommand(ctx, t.workDir, "grep", "-rn", args.Pattern, searchPath)
}

func (t *LocalTool) execGit(ctx context.Context, input string) (string, error) {
	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", fmt.Errorf("invalid input: %w", err)
	}
	return runCommand(ctx, t.workDir, "sh", "-c", "git "+args.Command)
}

func (t *LocalTool) execWebBrowse(ctx context.Context, input string) (string, error) {
	var args struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", fmt.Errorf("invalid input: %w", err)
	}
	return runCommand(ctx, t.workDir, "curl", "-sL", "--max-time", "30", args.URL)
}

func (t *LocalTool) execPythonExec(ctx context.Context, input string) (string, error) {
	var args struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		return "", fmt.Errorf("invalid input: %w", err)
	}
	return runCommand(ctx, t.workDir, "python3", "-c", args.Code)
}

// --- Helpers ---

func (t *LocalTool) resolvePath(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(t.workDir, p)
}

func runCommand(ctx context.Context, dir string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	result := string(output)
	if err != nil {
		// Include output even on error (useful for compilation errors, etc.)
		if result != "" {
			return result, nil
		}
		return "", fmt.Errorf("command failed: %w", err)
	}
	return result, nil
}

func isPrintable(s string) bool {
	for _, r := range s {
		if r < 32 && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

// CreateLocalTools creates all local tools for the agent worker.
func CreateLocalTools(workDir string, toolNames []string) []LocalToolInterface {
	defs := map[string]struct {
		desc string
	}{
		"shell":       {desc: "Execute a shell command"},
		"read_file":   {desc: "Read file contents"},
		"write_file":  {desc: "Write content to a file"},
		"list_files":  {desc: "List files in a directory"},
		"search":      {desc: "Search for text patterns in files"},
		"git":         {desc: "Execute git commands"},
		"web_browse":  {desc: "Fetch content from a URL"},
		"python_exec": {desc: "Execute Python code"},
	}

	var tools []LocalToolInterface
	for _, name := range toolNames {
		if def, ok := defs[name]; ok {
			tools = append(tools, &LocalTool{name: name, description: def.desc, workDir: workDir})
		}
	}
	return tools
}

// LocalToolInterface matches the langchaingo tools.Tool interface
type LocalToolInterface interface {
	Name() string
	Description() string
	Call(ctx context.Context, input string) (string, error)
}
