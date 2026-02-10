package agent

// ModelRequest contains the parameters needed to create an LLM model instance.
// With the agent-in-sandbox architecture, the actual LLM model is created
// inside the agent-worker sidecar. This struct is used only to pass config.
type ModelRequest struct {
	Provider  string // "anthropic", "openai"
	ModelName string // "claude-sonnet-4-20250514", "gpt-4o"
	APIKey    string // User's own API key (BYOK, required)
}
