package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// FileReadTool reads file contents
type FileReadTool struct {
	workDir string
}

func NewFileReadTool(workDir string) *FileReadTool {
	return &FileReadTool{workDir: workDir}
}

func (t *FileReadTool) Name() string {
	return "file_read"
}

func (t *FileReadTool) Description() string {
	return "Read contents of a file"
}

func (t *FileReadTool) Execute(ctx context.Context, args map[string]interface{}) (interface{}, error) {
	path, ok := args["path"].(string)
	if !ok {
		return nil, fmt.Errorf("path argument required")
	}

	// Validate path is within workDir
	fullPath := filepath.Join(t.workDir, path)
	if !strings.HasPrefix(fullPath, t.workDir) {
		return nil, fmt.Errorf("path outside working directory")
	}

	content, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, err
	}

	return string(content), nil
}

// FileWriteTool writes content to a file
type FileWriteTool struct {
	workDir string
}

func NewFileWriteTool(workDir string) *FileWriteTool {
	return &FileWriteTool{workDir: workDir}
}

func (t *FileWriteTool) Name() string {
	return "file_write"
}

func (t *FileWriteTool) Description() string {
	return "Write content to a file"
}

func (t *FileWriteTool) Execute(ctx context.Context, args map[string]interface{}) (interface{}, error) {
	path, ok := args["path"].(string)
	if !ok {
		return nil, fmt.Errorf("path argument required")
	}

	content, ok := args["content"].(string)
	if !ok {
		return nil, fmt.Errorf("content argument required")
	}

	// Validate path is within workDir
	fullPath := filepath.Join(t.workDir, path)
	if !strings.HasPrefix(fullPath, t.workDir) {
		return nil, fmt.Errorf("path outside working directory")
	}

	// Ensure directory exists
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"success": true,
		"path":    path,
		"bytes":   len(content),
	}, nil
}

// ShellTool executes shell commands
type ShellTool struct {
	workDir        string
	allowedCommands []string
}

func NewShellTool(workDir string, allowedCommands []string) *ShellTool {
	if allowedCommands == nil {
		allowedCommands = []string{"ls", "cat", "grep", "find", "echo", "pwd", "cd", "mkdir", "rm", "cp", "mv", "git", "npm", "node", "python", "pip", "go"}
	}
	return &ShellTool{
		workDir:        workDir,
		allowedCommands: allowedCommands,
	}
}

func (t *ShellTool) Name() string {
	return "shell"
}

func (t *ShellTool) Description() string {
	return "Execute shell commands"
}

func (t *ShellTool) Execute(ctx context.Context, args map[string]interface{}) (interface{}, error) {
	command, ok := args["command"].(string)
	if !ok {
		return nil, fmt.Errorf("command argument required")
	}

	// Parse command to check if it's allowed
	parts := strings.Fields(command)
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty command")
	}

	baseCmd := filepath.Base(parts[0])
	allowed := false
	for _, cmd := range t.allowedCommands {
		if baseCmd == cmd {
			allowed = true
			break
		}
	}

	if !allowed {
		return nil, fmt.Errorf("command not allowed: %s", baseCmd)
	}

	// Execute command directly (no sh -c) to prevent injection
	cmd := exec.CommandContext(ctx, parts[0], parts[1:]...)
	cmd.Dir = t.workDir

	output, err := cmd.CombinedOutput()
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"output":  string(output),
			"error":   err.Error(),
		}, nil
	}

	return map[string]interface{}{
		"success": true,
		"output":  string(output),
	}, nil
}

// ListFilesTool lists files in a directory
type ListFilesTool struct {
	workDir string
}

func NewListFilesTool(workDir string) *ListFilesTool {
	return &ListFilesTool{workDir: workDir}
}

func (t *ListFilesTool) Name() string {
	return "list_files"
}

func (t *ListFilesTool) Description() string {
	return "List files in a directory"
}

func (t *ListFilesTool) Execute(ctx context.Context, args map[string]interface{}) (interface{}, error) {
	path, _ := args["path"].(string)
	if path == "" {
		path = "."
	}

	fullPath := filepath.Join(t.workDir, path)
	if !strings.HasPrefix(fullPath, t.workDir) {
		return nil, fmt.Errorf("path outside working directory")
	}

	entries, err := os.ReadDir(fullPath)
	if err != nil {
		return nil, err
	}

	var files []map[string]interface{}
	for _, entry := range entries {
		info, err := entry.Info()
		var size int64
		if err == nil && info != nil {
			size = info.Size()
		}
		files = append(files, map[string]interface{}{
			"name":  entry.Name(),
			"isDir": entry.IsDir(),
			"size":  size,
		})
	}

	return files, nil
}

// SearchTool searches for text in files
type SearchTool struct {
	workDir string
}

func NewSearchTool(workDir string) *SearchTool {
	return &SearchTool{workDir: workDir}
}

func (t *SearchTool) Name() string {
	return "search"
}

func (t *SearchTool) Description() string {
	return "Search for text pattern in files"
}

func (t *SearchTool) Execute(ctx context.Context, args map[string]interface{}) (interface{}, error) {
	pattern, ok := args["pattern"].(string)
	if !ok {
		return nil, fmt.Errorf("pattern argument required")
	}

	path, _ := args["path"].(string)
	if path == "" {
		path = "."
	}

	fullPath := filepath.Join(t.workDir, path)
	if !strings.HasPrefix(fullPath, t.workDir) {
		return nil, fmt.Errorf("path outside working directory")
	}

	cmd := exec.CommandContext(ctx, "grep", "-rn", pattern, fullPath)
	output, _ := cmd.CombinedOutput()

	lines := strings.Split(string(output), "\n")
	var results []map[string]string
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) >= 3 {
			results = append(results, map[string]string{
				"file":    strings.TrimPrefix(parts[0], t.workDir+"/"),
				"line":    parts[1],
				"content": parts[2],
			})
		}
	}

	return results, nil
}

// GitTool provides Git operations
type GitTool struct {
	workDir string
}

func NewGitTool(workDir string) *GitTool {
	return &GitTool{workDir: workDir}
}

func (t *GitTool) Name() string {
	return "git"
}

func (t *GitTool) Description() string {
	return "Execute Git commands (status, add, commit, push, pull, diff, log)"
}

func (t *GitTool) Execute(ctx context.Context, args map[string]interface{}) (interface{}, error) {
	operation, ok := args["operation"].(string)
	if !ok {
		return nil, fmt.Errorf("operation argument required")
	}

	allowedOps := map[string]bool{
		"status": true, "add": true, "commit": true, "push": true,
		"pull": true, "diff": true, "log": true, "branch": true,
		"checkout": true, "init": true, "clone": true,
	}

	if !allowedOps[operation] {
		return nil, fmt.Errorf("git operation not allowed: %s", operation)
	}

	gitArgs := []string{operation}

	// Add additional arguments based on operation
	if extraArgs, ok := args["args"].([]interface{}); ok {
		for _, arg := range extraArgs {
			if s, ok := arg.(string); ok {
				gitArgs = append(gitArgs, s)
			}
		}
	}

	if message, ok := args["message"].(string); ok && operation == "commit" {
		gitArgs = append(gitArgs, "-m", message)
	}

	cmd := exec.CommandContext(ctx, "git", gitArgs...)
	cmd.Dir = t.workDir

	output, err := cmd.CombinedOutput()
	return map[string]interface{}{
		"success": err == nil,
		"output":  string(output),
	}, nil
}

// WebBrowseTool fetches web page content
type WebBrowseTool struct{}

func NewWebBrowseTool() *WebBrowseTool {
	return &WebBrowseTool{}
}

func (t *WebBrowseTool) Name() string        { return "web_browse" }
func (t *WebBrowseTool) Description() string  { return "Fetch content from a URL" }

func (t *WebBrowseTool) Execute(ctx context.Context, args map[string]interface{}) (interface{}, error) {
	url, ok := args["url"].(string)
	if !ok {
		return nil, fmt.Errorf("url argument required")
	}

	cmd := exec.CommandContext(ctx, "curl", "-sL", "--max-time", "30", url)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"error":   err.Error(),
		}, nil
	}

	// Truncate if too large
	content := string(output)
	if len(content) > 50000 {
		content = content[:50000] + "\n... (truncated)"
	}

	return map[string]interface{}{
		"success": true,
		"content": content,
		"url":     url,
	}, nil
}

// PythonExecTool executes Python scripts
type PythonExecTool struct {
	workDir string
}

func NewPythonExecTool(workDir string) *PythonExecTool {
	return &PythonExecTool{workDir: workDir}
}

func (t *PythonExecTool) Name() string        { return "python_exec" }
func (t *PythonExecTool) Description() string  { return "Execute Python code" }

func (t *PythonExecTool) Execute(ctx context.Context, args map[string]interface{}) (interface{}, error) {
	code, ok := args["code"].(string)
	if !ok {
		return nil, fmt.Errorf("code argument required")
	}

	// Write code to unique temp file to avoid race conditions
	tmpFile, err := os.CreateTemp(t.workDir, "agent_script_*.py")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp script: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpFile.WriteString(code); err != nil {
		tmpFile.Close()
		return nil, fmt.Errorf("failed to write temp script: %w", err)
	}
	tmpFile.Close()

	cmd := exec.CommandContext(ctx, "python3", tmpPath)
	cmd.Dir = t.workDir

	output, err := cmd.CombinedOutput()
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"output":  string(output),
			"error":   err.Error(),
		}, nil
	}

	return map[string]interface{}{
		"success": true,
		"output":  string(output),
	}, nil
}
