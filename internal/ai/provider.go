package ai

import (
	"context"

	"studsphere/backend/internal/shared/config"
)

// Provider defines the interface for LLM streaming implementations.
type Provider interface {
	// StreamChat sends messages to the LLM and calls onToken for each streamed token.
	// Returns the complete response text.
	StreamChat(ctx context.Context, messages []Message, onToken func(string)) (string, error)
}

// ModelProvider is the optional capability of running one request on a named
// model instead of the provider's configured default. Planning and translation
// use it to reach the small router model.
type ModelProvider interface {
	StreamChatModel(ctx context.Context, model string, messages []Message, onToken func(string)) (string, error)
}

// streamOnModel sends messages on model when the provider can target a model
// per request and model is set, and on the provider's configured default
// otherwise.
func streamOnModel(ctx context.Context, p Provider, model string, messages []Message, onToken func(string)) (string, error) {
	if mp, ok := p.(ModelProvider); ok && model != "" {
		return mp.StreamChatModel(ctx, model, messages, onToken)
	}
	return p.StreamChat(ctx, messages, onToken)
}

// NewProvider creates the configured OpenAI-compatible API provider.
func NewProvider() Provider {
	return &OpenAIProvider{baseURL: config.AppConfig.LLMBaseURL, model: config.AppConfig.LLMModel, apiKey: config.AppConfig.LLMAPIKey}
}
