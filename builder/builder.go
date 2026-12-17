// Package builder has a model write a mini app, or change one. The first answer
// can be used at once, while the model checks and corrects it.
package builder

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/xleotranx/hako/llm"
	"github.com/xleotranx/hako/miniapp"
	"github.com/xleotranx/hako/openui"
)

var (
	// ErrNoApp tells that the model's reply holds no app to draw.
	ErrNoApp = errors.New("no app in the reply")
	// ErrNoChange tells that the model's reply changes nothing.
	ErrNoChange = errors.New("no change in the reply")
)

// Builder is the model to ask. Its zero value has no API key, which only a
// model on this machine does without.
type Builder struct {
	Client  *llm.Client // nil for a new one
	BaseURL string      // "" for llm.DefaultBaseURL
	APIKey  string
	Model   string // "" for llm.DefaultModel
}

// Job is an app to write or to change.
type Job struct {
	Request string // what the user first asked the app to be
	Base    string // the program to change, or "" for a new app
	Change  string // what to change in Base
	System  string // the system prompt, or "" for SystemPrompt

	// Compile optionally handles a host-specific reply format. Return handled
	// false for ordinary OpenUI. A handled error requests a corrected reply
	// from the model, so its text must be safe to share with the provider.
	Compile func(reply string) (source string, handled bool, err error)

	// Drawing, unless nil, gets all that has come so far of a new app, to draw
	// while streaming. A change is not shown before it is whole.
	Drawing func(src string)
	// Usable, unless nil, gets the first whole program, which the user may use
	// while it is checked. Build returns the checked one.
	Usable func(src string)
}

// SystemPrompt tells a model how to write an app.
func SystemPrompt() string {
	return miniapp.Prompt() + "\nToday is " + time.Now().Format(time.DateOnly) + "."
}

// Build does job and returns the program. It takes seconds to minutes, so run
// it in the background. It calls job's functions from there.
func (b Builder) Build(ctx context.Context, job Job) (string, error) {
	client := b.Client
	if client == nil {
		client = llm.NewClient()
	}
	system := job.System
	if system == "" {
		system = SystemPrompt()
	}
	msgs := []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: job.Request}}
	if job.Base != "" {
		msgs = append(msgs, llm.Message{Role: "assistant", Content: job.Base}, llm.Message{Role: "user", Content: miniapp.EditRequest(job.Change)})
	}
	ask := func(msgs []llm.Message, thinking llm.Thinking, onDelta func(string)) (string, error) {
		reply, _, err := client.Stream(ctx, llm.Request{
			BaseURL: b.BaseURL, APIKey: b.APIKey, Model: b.Model, Messages: msgs, Thinking: thinking,
		}, onDelta)
		return reply, err
	}

	var sofar strings.Builder
	reply, err := ask(msgs, llm.ThinkNot, func(delta string) {
		sofar.WriteString(delta)
		if job.Drawing != nil && job.Base == "" {
			job.Drawing(sofar.String())
		}
	})
	if err != nil {
		return "", err
	}
	if job.Compile != nil {
		for attempt := 0; ; attempt++ {
			src, handled, problem := job.Compile(reply)
			if !handled {
				break
			}
			if problem == nil || attempt == 2 {
				return src, problem
			}
			msgs = append(msgs, llm.Message{Role: "assistant", Content: reply}, llm.Message{Role: "user", Content: "Correct the complete app and return it again. " + problem.Error()})
			reply, err = ask(msgs, llm.ThinkNot, nil)
			if err != nil {
				return "", err
			}
		}
	}
	draft := openui.Merge(job.Base, reply)
	if draft == job.Base && job.Base != "" {
		return "", ErrNoChange
	}
	if _, ok := miniapp.Check(draft); ok && job.Usable != nil {
		job.Usable(draft)
	}
	src, ok := miniapp.Finish(job.Base, reply, llm.CanSetThinking(b.BaseURL, b.Model), func(src, request string, think bool) (string, error) {
		thinking := llm.ThinkNot
		if think {
			thinking = llm.ThinkLittle
		}
		return ask(append(slices.Clip(msgs), llm.Message{Role: "assistant", Content: src}, llm.Message{Role: "user", Content: request}), thinking, nil)
	})
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case !ok:
		return "", ErrNoApp
	}
	return src, nil
}
