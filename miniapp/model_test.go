package miniapp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xleotranx/hako/llm"
)

// requests are apps that people may ask for, each to need other parts of the library.
var requests = []struct{ name, ask string }{
	{"habits", "A habit tracker. I add habits, tick each one off for today, and see my streaks."},
	{"tip", "Split a restaurant bill between friends, with a tip."},
	{"pomodoro-log", "Log my focus sessions: what I worked on and for how many minutes, with a chart of minutes by project."},
	{"packing", "A packing list for a 5 day beach trip, with things grouped by category, and a button to reset all the ticks."},
	{"kanban", "A small kanban board with To do, Doing and Done. I can add cards and move them between columns."},
	{"workout", "Track my weight over time. I enter a weight for a date, and see a line chart, my lowest, and the change since I started."},
	{"quiz", "Flashcards: I add a question and an answer, then study them one at a time, showing the answer and going to the next."},
	{"loan", "A loan calculator: amount, yearly interest and years give the monthly payment, the total interest, and a chart of both parts."},
	{"contacts", "A list of clients with name, company, email and status (lead, active, past). I can search, filter by status, add, edit and delete."},
	{"vietnamese", "Làm cho tôi một ứng dụng ghi chép chi tiêu hằng ngày bằng VND, có tổng theo từng loại."},
}

// more are requests that the prompt was not written with in mind.
var more = []struct{ name, ask string }{
	{"meals", "Plan my dinners for the week, one for each day, and make a shopping list from what I type for each."},
	{"books", "Books I'm reading: title, author, pages and the page I'm on. Show my progress, and let me edit a book."},
	{"timesheet", "Track hours for my freelance clients. Each client has an hourly rate. Show what each one owes me, and let me mark hours as paid."},
	{"decision", "Help me decide between options: I add options and criteria with weights, score each option, and see the winner."},
	{"inventory", "Stock of my small shop: product, quantity, price. Buttons to add or take one, a warning when fewer than 5 are left, and the total value."},
	{"water", "Water intake: one tap adds a glass, a goal I can set, and the last 7 days as a chart."},
	{"notes", "Standup today: Ana finishes the login page by Friday. Ben is blocked on the API key, needs Chris. Chris reviews the budget, 12,400 of 15,000 spent. Launch is on January 20."},
	{"seating", "Guests for my wedding with table number, meal choice and whether they confirmed. I want counts for each meal and for each table."},
}

// TestModel asks a model for apps and runs them. It calls the provider with
// an API key, so it runs only when MINIAPP_MODEL names a folder to save the
// programs in. Those already there are run again, not asked for.
func TestModel(t *testing.T) {
	dir := os.Getenv("MINIAPP_MODEL")
	if dir == "" {
		t.Skip("MINIAPP_MODEL is not set")
	}
	key := strings.TrimSpace(os.Getenv("OPENCODE_API_KEY"))
	if key == "" {
		key = strings.TrimSpace(os.Getenv("OPENCODE_GO_KEY"))
		if key == "" {
			t.Fatal("set OPENCODE_API_KEY or OPENCODE_GO_KEY")
		}
	}
	requests := slices.Concat(requests, more)
	ask := func(name string, thinking llm.Thinking, messages ...llm.Message) string {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		first, start := time.Duration(0), time.Now()
		src, _, err := llm.NewClient().Stream(ctx, llm.Request{
			APIKey: key, Model: os.Getenv("MINIAPP_MODEL_NAME"), Thinking: thinking,
			Messages: append([]llm.Message{{Role: "system", Content: Prompt() + "\nToday is " + time.Now().Format(time.DateOnly) + "."}}, messages...),
		}, func(string) {
			if first == 0 {
				first = time.Since(start)
			}
		})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return ""
		}
		t.Logf("%s: first text after %.1fs, all %d bytes after %.1fs", name, first.Seconds(), len(src), time.Since(start).Seconds())
		return src
	}
	for _, r := range requests {
		path := filepath.Join(dir, r.name+".oui")
		if _, err := os.Stat(path); err == nil {
			continue
		}
		wanted := llm.Message{Role: "user", Content: r.ask}
		src := ask(r.name, llm.ThinkNot, wanted)
		if src == "" {
			continue
		}
		if err := os.WriteFile(path+".first", []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		src, _ = Finish("", src, true, func(src, request string, think bool) (string, error) {
			thinking := llm.ThinkNot
			if think {
				thinking = llm.ThinkLittle
			}
			t.Logf("%s: %s", r.name, request)
			reply := ask(r.name+" again", thinking, wanted, llm.Message{Role: "assistant", Content: src}, llm.Message{Role: "user", Content: request})
			t.Logf("%s answers: %s", r.name, reply)
			return reply, nil
		})
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range requests {
		src, err := os.ReadFile(filepath.Join(dir, r.name+".oui"))
		if err != nil {
			continue
		}
		t.Run(r.name, func(t *testing.T) {
			w := open(t, string(src), nil)
			for _, p := range w.app.Problems() {
				t.Error(p)
			}
			w.shot(r.name)
		})
	}
}
