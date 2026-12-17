# Hako

Describe a small app, and Hako builds it: a real one, drawn with native Mac
components, that keeps what you enter in it.

This repository is a Go library, and a Mac app on top of it.

| Package | What it is |
| --- | --- |
| `builder` | Asks a model for an app or a change, and has it checked and corrected |
| `miniapp` | The components, the prompt, and `App`, which runs a program and draws it |
| `openui` | Reads and runs OpenUI Lang, the language that the model writes |
| `llm` | Streams from any provider with an OpenAI-compatible API |
| `cmd/hako` | The Mac app; its parts are in `internal` |

## Run the app

```sh
echo 'OPENCODE_API_KEY=your-key' > .env
make dev
```

`make dev` rebuilds the app as you edit, also for a change in the library. Without
`.env`, add the key in Settings; it goes to the Keychain. Apps are files in the
app's data folder, one for each.

## Use the library

```go
b := builder.Builder{APIKey: key}
src, err := b.Build(ctx, builder.Job{
	Request: "A habit tracker with streaks",
	Usable:  func(draft string) { /* show it while it is checked */ },
})

app := miniapp.New(host, savedState) // on the UI thread
app.SetProgram(src, false)
app.View(c, nil)    // in a frame
state := app.State() // keep it with src
```

`host` does what an app can't do itself: see `miniapp.Host`.

## Check

`make check` runs the lifetime vet, lint, the tests with the race detector and
without cgo, and the build. To try the prompt on a real model, name a folder for
the programs it writes:

```sh
MINIAPP_MODEL=/tmp/apps MINIAPP_SHOTS=/tmp/apps go test ./miniapp -run TestModel -v -timeout 20m
```

`openui` follows the OpenUI project; see [its licence](openui/LICENSE) and
[the notices](THIRD_PARTY_NOTICES.md).
