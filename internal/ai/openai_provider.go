package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"studsphere/backend/internal/shared/config"
)

// OpenAIProvider implements the OpenAI-compatible chat completions API.
// It works with OpenAI, OpenRouter, and other hosted API providers.
type OpenAIProvider struct {
	baseURL string
	model   string
	apiKey  string
}

type openAIResponseFormat struct {
	Type string `json:"type"`
}

type openAIStreamRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Stream      bool      `json:"stream"`
	Temperature float64   `json:"temperature"`
	MaxTokens   int       `json:"max_tokens"`
	// ReasoningEffort is only sent for providers that take it (SubQ).
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	ResponseFormat  any    `json:"response_format,omitempty"`
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// llmTemperature is the configured LLM_TEMPERATURE, or 0.1 when unset.
func llmTemperature() float64 {
	if config.AppConfig != nil && config.AppConfig.LLMTemperature > 0 {
		return config.AppConfig.LLMTemperature
	}
	return 0.1
}

func llmMaxTokens() int {
	if config.AppConfig != nil && config.AppConfig.LLMMaxTokens > 0 {
		return config.AppConfig.LLMMaxTokens
	}
	return 1024
}

func llmReasoningEffort() string {
	if config.AppConfig == nil {
		return ""
	}
	return config.AppConfig.LLMReasoningEffort
}

// answerSchema is the reply shape the system prompt asks for, as a strict JSON
// Schema for providers that only take json_schema (SubQ): every property is
// required and additionalProperties is false.
var answerSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"answer":  map[string]any{"type": "string"},
		"sources": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"required":             []string{"answer", "sources"},
	"additionalProperties": false,
}

// llmResponseFormat returns the response_format field: json_object by default,
// a strict json_schema when LLM_RESPONSE_FORMAT=json_schema, or nothing for
// "none" (a nil interface is omitted).
func llmResponseFormat() any {
	mode := ""
	if config.AppConfig != nil {
		mode = config.AppConfig.LLMResponseFormat
	}
	switch mode {
	case "none":
		return nil
	case "json_schema":
		return map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "strict": true, "schema": answerSchema}}
	default:
		return &openAIResponseFormat{Type: "json_object"}
	}
}

func (p *OpenAIProvider) StreamChat(ctx context.Context, messages []Message, onToken func(string)) (string, error) {
	return p.streamChat(ctx, p.model, messages, onToken)
}

// StreamChatModel runs one request on model instead of the configured default,
// so routing calls can use a smaller, cheaper model.
func (p *OpenAIProvider) StreamChatModel(ctx context.Context, model string, messages []Message, onToken func(string)) (string, error) {
	return p.streamChat(ctx, model, messages, onToken)
}

func (p *OpenAIProvider) streamChat(ctx context.Context, model string, messages []Message, onToken func(string)) (string, error) {
	baseURL := strings.TrimRight(p.baseURL, "/")
	if baseURL == "" {
		return "", errors.New("LLM_BASE_URL is not set")
	}
	if model == "" {
		return "", errors.New("LLM_MODEL is not set")
	}
	if p.apiKey == "" {
		return "", errors.New("LLM_API_KEY or OPENROUTER_API_KEY is not set")
	}

	// ponytail: json_object requires a model that supports response_format — drop the field if switching to one that 400s on it
	body, err := json.Marshal(openAIStreamRequest{Model: model, Messages: messages, Stream: true, Temperature: llmTemperature(), MaxTokens: llmMaxTokens(), ReasoningEffort: llmReasoningEffort(), ResponseFormat: llmResponseFormat()})
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	if strings.Contains(baseURL, "openrouter.ai") {
		req.Header.Set("HTTP-Referer", "https://studsphere.com")
		req.Header.Set("X-Title", "StudSphere")
	}

	log.Printf("ai: calling OpenAI-compatible API at %s with model %s", baseURL, model)
	resp, err := (&http.Client{Timeout: 180 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("LLM API at %s is not responding: %w", baseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("LLM API returned %d: %s", resp.StatusCode, truncate(string(respBody), 300))
	}

	var full strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if raw == "" {
			continue
		}
		if raw == "[DONE]" {
			break
		}
		var chunk openAIStreamChunk
		if err := json.Unmarshal([]byte(raw), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return full.String(), fmt.Errorf("LLM error: %s", chunk.Error.Message)
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.Content != "" {
				onToken(choice.Delta.Content)
				full.WriteString(choice.Delta.Content)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return full.String(), fmt.Errorf("error reading LLM stream: %w", err)
	}
	return full.String(), nil
}
