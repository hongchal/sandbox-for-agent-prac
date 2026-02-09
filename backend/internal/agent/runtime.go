package agent

import "context"

// Tool interface for agent tools - implemented by FileReadTool, ShellTool, etc. in tools.go
// This is the core interface that LangChainToolAdapter wraps into langchaingo tools.Tool
type Tool interface {
	Name() string
	Description() string
	Execute(ctx context.Context, args map[string]interface{}) (interface{}, error)
}
