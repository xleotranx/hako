package builder

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// model is a provider that gives the answers in turn, and again the last one.
func model(t *testing.T, answers ...string) (b Builder, bodies *[]string) {
	t.Helper()
	bodies = &[]string{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		answer := answers[min(len(*bodies), len(answers)-1)]
		*bodies = append(*bodies, string(raw))
		w.Header().Set("Content-Type", "text/event-stream")
		for part := range strings.SplitAfterSeq(answer, "\n") {
			chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": part}}}})
			_, _ = io.WriteString(w, "data: "+string(chunk)+"\n\n")
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(s.Close)
	return Builder{BaseURL: s.URL}, bodies
}

const counter = `root = App("Counter", [Text("" + $n), Button("Add", @Set($n, $n + 1))])
$n = 0`

func TestBuild(t *testing.T) {
	b, bodies := model(t, strings.ReplaceAll(counter, `"" + $n`, `"" + total`), "total = $n")
	var drawn []string
	usable := ""
	src, err := b.Build(context.Background(), Job{
		Request: "count things",
		Drawing: func(src string) { drawn = append(drawn, src) },
		Usable:  func(src string) { usable = src },
	})
	if err != nil || !strings.Contains(src, "total = $n") {
		t.Fatalf("src = %q, %v", src, err)
	}
	if len(drawn) != 2 || usable == "" || usable == src {
		t.Errorf("drawn %q, then usable %q", drawn, usable)
	}
	if got := *bodies; len(got) != 2 || !strings.Contains(got[0], "count things") || !strings.Contains(got[1], "No statement has the name total") {
		t.Errorf("asked %d times", len(got))
	}
}

func TestChange(t *testing.T) {
	b, bodies := model(t, `root = App("Tally", [Text("" + $n), Button("Add", @Set($n, $n + 1))])`)
	src, err := b.Build(context.Background(), Job{Request: "count things", Base: counter, Change: "rename it", Drawing: func(string) { t.Error("drew half a change") }})
	if err != nil || !strings.Contains(src, "Tally") || !strings.Contains(src, "$n = 0") {
		t.Errorf("src = %q, %v", src, err)
	}
	if !strings.Contains((*bodies)[0], "rename it") {
		t.Error("the model didn't get the change")
	}
}

func TestNoAppAndNoChange(t *testing.T) {
	b, _ := model(t, "I can't do that.")
	if _, err := b.Build(context.Background(), Job{Request: "x"}); !errors.Is(err, ErrNoApp) {
		t.Errorf("new app: %v", err)
	}
	b, _ = model(t, counter)
	if _, err := b.Build(context.Background(), Job{Request: "x", Base: counter, Change: "y"}); !errors.Is(err, ErrNoChange) {
		t.Errorf("change: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := b.Build(ctx, Job{Request: "x", Usable: func(string) { cancel() }}); ctx.Err() != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	cancel()
}

func TestCompileRepairsBeforePublishing(t *testing.T) {
	b, bodies := model(t, "incomplete", "complete")
	src, err := b.Build(t.Context(), Job{Request: "automate", Compile: func(raw string) (string, bool, error) {
		if raw == "incomplete" {
			return "", true, errors.New("missing script")
		}
		return counter, true, nil
	}, Usable: func(string) { t.Fatal("published before host validation") }})
	if err != nil || src != counter || len(*bodies) != 2 || !strings.Contains((*bodies)[1], "missing script") {
		t.Fatal(src, err)
	}
}
