package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEndpointNormalization(t *testing.T) {
	if got := Endpoint(""); got != "https://opencode.ai/zen/go/v1/chat/completions" {
		t.Fatalf("Endpoint(\"\") = %q", got)
	}
	if got := Endpoint("https://example.com/v1/"); got != "https://example.com/v1/chat/completions" {
		t.Fatalf("Endpoint with trailing slash = %q", got)
	}
	if got := Endpoint("https://example.com/v1/chat/completions"); got != "https://example.com/v1/chat/completions" {
		t.Fatalf("Endpoint already full = %q", got)
	}
}

func TestStreamSSEAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-opencode-session") == "" {
			t.Error("missing x-opencode-session header")
		}
		if r.Header.Get("Authorization") == "Bearer bad-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Hello "}}]}`)
		_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Hako!"}}]}`)
		_, _ = fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer srv.Close()

	client := NewClient()
	var chunks []string
	full, _, err := client.Stream(context.Background(), Request{
		BaseURL:  srv.URL,
		APIKey:   "good-key",
		Model:    DefaultModel,
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(d string) {
		chunks = append(chunks, d)
	})
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	if full != "Hello Hako!" || strings.Join(chunks, "") != "Hello Hako!" {
		t.Fatalf("got full=%q chunks=%v", full, chunks)
	}

	_, _, err = client.Stream(context.Background(), Request{
		BaseURL:  srv.URL,
		APIKey:   "bad-key",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, nil)
	if !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey, got %v", err)
	}

	_, _, err = client.Stream(context.Background(), Request{
		BaseURL:  "https://example.com/v1",
		APIKey:   "",
		Messages: []Message{{Role: "user", Content: "hi"}},
	}, nil)
	if !errors.Is(err, ErrMissingKey) {
		t.Fatalf("expected ErrMissingKey, got %v", err)
	}
}

func TestStreamRejectsOtherResponses(t *testing.T) {
	for _, tc := range []struct{ contentType, body string }{
		{"text/html", "<html>Log in to the network</html>"},
		{"application/json", `{"status":"ok"}`},
		{"text/event-stream", ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", tc.contentType)
			_, _ = w.Write([]byte(tc.body))
		}))
		if out, _, err := NewClient().Stream(context.Background(), Request{BaseURL: srv.URL}, nil); err == nil {
			t.Errorf("%s: Stream = %q, want an error", tc.contentType, out)
		}
		if _, err := NewClient().TestConnection(context.Background(), srv.URL, "", "m"); err == nil {
			t.Errorf("%s: TestConnection passed", tc.contentType)
		}
		srv.Close()
	}
}

func TestIsLocalURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://localhost:11434/v1": true, "http://127.0.0.1/v1": true, "http://[::1]:8080": true,
		"https://opencode.ai/zen": false, "http://localhost.example.com/v1": false, "": false,
	} {
		if got := IsLocalURL(raw); got != want {
			t.Errorf("IsLocalURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestThinking(t *testing.T) {
	if !CanSetThinking("", "") || CanSetThinking("https://example.com/v1", DefaultModel) || CanSetThinking("", "glm-5.3") {
		t.Error("thinking is set where it isn't known how, or not where it is")
	}
	var body string
	client := &Client{HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		return nil, errors.New("stop")
	})}}
	for thinking, want := range map[Thinking]string{ThinkNot: `"thinking":{"type":"disabled"}}`, ThinkLittle: `"thinking":{"type":"enabled"},"reasoning_effort":"low"}`, ThinkAsUsual: `"stream":true}`} {
		_, _, _ = client.Stream(context.Background(), Request{APIKey: "k", Thinking: thinking}, nil)
		if !strings.HasSuffix(body, want) {
			t.Errorf("%d: %s", thinking, body)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
