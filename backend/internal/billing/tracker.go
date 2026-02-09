package billing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tmc/langchaingo/llms"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
)

// TrackedModel wraps llms.Model to automatically track usage for audit purposes.
// All keys are user-provided (BYOK) - billing happens directly between user and LLM provider.
// The platform only records usage for transparency and analytics.
type TrackedModel struct {
	inner       llms.Model
	ownerID     string
	sandboxID   string
	sessionID   string
	billingRepo *repository.BillingRepository
	pricing     *model.ModelPricing
}

// Compile-time interface check
var _ llms.Model = (*TrackedModel)(nil)

// TrackedModelOpts contains options for creating a TrackedModel
type TrackedModelOpts struct {
	OwnerID     string
	SandboxID   string
	SessionID   string
	BillingRepo *repository.BillingRepository
	Pricing     *model.ModelPricing
}

// NewTrackedModel creates a new tracked model wrapper
func NewTrackedModel(inner llms.Model, opts TrackedModelOpts) *TrackedModel {
	return &TrackedModel{
		inner:       inner,
		ownerID:     opts.OwnerID,
		sandboxID:   opts.SandboxID,
		sessionID:   opts.SessionID,
		billingRepo: opts.BillingRepo,
		pricing:     opts.Pricing,
	}
}

// GenerateContent implements llms.Model with retry and usage tracking (audit)
func (t *TrackedModel) GenerateContent(
	ctx context.Context,
	messages []llms.MessageContent,
	options ...llms.CallOption,
) (*llms.ContentResponse, error) {
	// Call LLM with retry (exponential backoff: 1s, 2s, 4s)
	var resp *llms.ContentResponse
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		resp, err = t.inner.GenerateContent(ctx, messages, options...)
		if err == nil {
			break
		}
		if !isRetryable(err) {
			return nil, err
		}
		time.Sleep(time.Duration(1<<attempt) * time.Second)
	}
	if err != nil {
		return nil, fmt.Errorf("LLM call failed after 3 retries: %w", err)
	}

	// Extract token usage and calculate estimated cost (for user reference)
	inputTokens, outputTokens := extractTokenUsage(resp)
	cost := t.calculateCost(inputTokens, outputTokens)

	// Record usage asynchronously (audit log - does not block response)
	if t.billingRepo != nil {
		record := &model.UsageRecord{
			SessionID:    t.sessionID,
			SandboxID:    t.sandboxID,
			OwnerID:      t.ownerID,
			Provider:     t.pricing.Provider,
			Model:        t.pricing.ModelName,
			BillingMode:  model.BillingModeBYOK,
			InputTokens:  inputTokens,
			OutputTokens: outputTokens,
			Cost:         cost,
		}
		go t.billingRepo.RecordUsage(context.Background(), record)
	}

	return resp, nil
}

// Call implements the convenience method of llms.Model
func (t *TrackedModel) Call(ctx context.Context, prompt string, options ...llms.CallOption) (string, error) {
	return llms.GenerateFromSinglePrompt(ctx, t, prompt, options...)
}

func (t *TrackedModel) calculateCost(inputTokens, outputTokens int) float64 {
	if t.pricing == nil {
		return 0
	}
	inputCost := float64(inputTokens) / 1_000_000.0 * t.pricing.InputPer1MTokens
	outputCost := float64(outputTokens) / 1_000_000.0 * t.pricing.OutputPer1MTokens
	return inputCost + outputCost
}

// extractTokenUsage extracts token counts from a langchaingo response
func extractTokenUsage(resp *llms.ContentResponse) (inputTokens, outputTokens int) {
	if resp == nil || len(resp.Choices) == 0 {
		return 0, 0
	}
	info := resp.Choices[0].GenerationInfo
	if info == nil {
		return 0, 0
	}
	if v, ok := info["InputTokens"]; ok {
		inputTokens, _ = v.(int)
	}
	if v, ok := info["OutputTokens"]; ok {
		outputTokens, _ = v.(int)
	}
	// Fallback: some providers use different keys
	if inputTokens == 0 {
		if v, ok := info["PromptTokens"]; ok {
			inputTokens, _ = v.(int)
		}
	}
	if outputTokens == 0 {
		if v, ok := info["CompletionTokens"]; ok {
			outputTokens, _ = v.(int)
		}
	}
	return
}

func isRetryable(err error) bool {
	errStr := err.Error()
	return strings.Contains(errStr, "429") || strings.Contains(errStr, "500") ||
		strings.Contains(errStr, "503") || strings.Contains(errStr, "timeout")
}
