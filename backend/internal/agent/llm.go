package agent

import (
	"fmt"

	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/anthropic"
	"github.com/tmc/langchaingo/llms/openai"
)

// ModelRequest contains the parameters needed to create an LLM model instance
type ModelRequest struct {
	Provider  string // "anthropic", "openai"
	ModelName string // "claude-opus-4-6", "gpt-4o"
	APIKey    string // User's own API key (BYOK, required)
}

// CreateModel creates an llms.Model using the user's API key (BYOK only).
// Returns an error if no API key is provided.
func CreateModel(req ModelRequest) (llms.Model, error) {
	if req.APIKey == "" {
		return nil, fmt.Errorf("API key is required: register your %s key via POST /api/v1/api-keys", req.Provider)
	}

	switch req.Provider {
	case "anthropic":
		return anthropic.New(
			anthropic.WithToken(req.APIKey),
			anthropic.WithModel(req.ModelName),
		)
	case "openai":
		return openai.New(
			openai.WithToken(req.APIKey),
			openai.WithModel(req.ModelName),
		)
	default:
		return nil, fmt.Errorf("unsupported provider: %s", req.Provider)
	}
}
