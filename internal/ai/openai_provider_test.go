package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"studsphere/backend/internal/shared/config"
)

// Some providers (SubQ) only accept temperature 1, so the value is configurable
// and defaults to 0.1 when unset.
func TestOpenAIProviderSendsConfiguredTemperature(t *testing.T) {
	var got float64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Temperature float64 `json:"temperature"`
		}
		_ = json.Unmarshal(body, &req)
		got = req.Temperature
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	defer func() { config.AppConfig = nil }()

	p := &OpenAIProvider{baseURL: srv.URL, model: "m", apiKey: "k"}
	for _, c := range []struct {
		name string
		cfg  *config.Config
		want float64
	}{
		{"no config keeps the default", nil, 0.1},
		{"unset keeps the default", &config.Config{}, 0.1},
		{"configured value is sent", &config.Config{LLMTemperature: 1}, 1},
	} {
		config.AppConfig = c.cfg
		if _, err := p.StreamChat(context.Background(), []Message{{Role: "user", Content: "hi"}}, func(string) {}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: temperature = %v, want %v", c.name, got, c.want)
		}
	}
}

// captureBody runs one StreamChat against a stub server and returns the JSON
// body the provider sent.
func captureBody(t *testing.T, cfg *config.Config) map[string]any {
	t.Helper()
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	config.AppConfig = cfg
	defer func() { config.AppConfig = nil }()
	p := &OpenAIProvider{baseURL: srv.URL, model: "m", apiKey: "k"}
	if _, err := p.StreamChat(context.Background(), []Message{{Role: "user", Content: "hi"}}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestOpenAIProviderDefaultsAreUnchanged(t *testing.T) {
	body := captureBody(t, nil)
	if body["max_tokens"] != float64(1024) {
		t.Errorf("max_tokens = %v, want 1024", body["max_tokens"])
	}
	if _, ok := body["reasoning_effort"]; ok {
		t.Errorf("reasoning_effort sent by default: %v", body["reasoning_effort"])
	}
	rf, _ := body["response_format"].(map[string]any)
	if rf["type"] != "json_object" {
		t.Errorf("response_format = %v, want json_object", body["response_format"])
	}
}

func TestOpenAIProviderSubQOptions(t *testing.T) {
	body := captureBody(t, &config.Config{LLMMaxTokens: 4096, LLMReasoningEffort: "low", LLMResponseFormat: "json_schema"})
	if body["max_tokens"] != float64(4096) {
		t.Errorf("max_tokens = %v, want 4096", body["max_tokens"])
	}
	if body["reasoning_effort"] != "low" {
		t.Errorf("reasoning_effort = %v, want low", body["reasoning_effort"])
	}
	rf, _ := body["response_format"].(map[string]any)
	if rf["type"] != "json_schema" {
		t.Fatalf("response_format = %v, want json_schema", body["response_format"])
	}
	js, _ := rf["json_schema"].(map[string]any)
	schema, _ := js["schema"].(map[string]any)
	if js["name"] == "" || js["strict"] != true || schema["additionalProperties"] != false {
		t.Errorf("json_schema = %v, want a named strict schema with additionalProperties false", js)
	}
	req, _ := schema["required"].([]any)
	if len(req) != 2 {
		t.Errorf("required = %v, want answer and sources", req)
	}
}

func TestOpenAIProviderResponseFormatNone(t *testing.T) {
	body := captureBody(t, &config.Config{LLMResponseFormat: "none"})
	if _, ok := body["response_format"]; ok {
		t.Errorf("response_format = %v, want it omitted", body["response_format"])
	}
}
