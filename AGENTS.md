# AGENTS.md — Hako

Hako builds small native Mac apps from a description. One Go module,
`github.com/xleotranx/hako`, holds a library and the Mac app on top of it.

## Rules

1. The library (`openui`, `miniapp`, `llm`, `builder`) never imports `internal` or
   `cmd`, and other apps use it: keep its public API small and documented.
2. `openui` is pure: it draws nothing and calls nothing. Programs come from a model,
   so nothing in one may panic, hang or exhaust memory.
3. `miniapp` owns the components and the prompt that tells the model of them. Change
   both together. The examples in the prompt must run without problems.
4. Plugin state belongs to the UI thread. Background work runs with `kernel.Go` or
   `Scope.Spawn`, never a raw `go` statement.
5. Every colour comes from `native.PaletteFor`.
6. `CGO_ENABLED=0 go test ./...` must pass.

`depguard` and `guards_test.go` enforce 1, 4 and 5.

## Verification

`GOWORK=off make check`. Use a temporary `HAKO_DATA_DIR` for experiments and
screenshots: `HAKO_CAPTURE=/path.png HAKO_APPEARANCE=light|dark go run ./cmd/hako`.
Never print or commit an API key; `.env` is ignored by git.
