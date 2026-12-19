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
