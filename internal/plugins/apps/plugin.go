// Package apps is the plugin that builds, runs and keeps the user's apps.
package apps

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/xleotranx/hako/builder"
	"github.com/xleotranx/hako/internal/store"
	"github.com/xleotranx/hako/llm"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xleotranx/wada-kit/contract/settings"
	"github.com/xleotranx/wada-kit/contract/shell"
	"github.com/xleotranx/wada-kit/kernel"
	"github.com/xleotranx/wada-kit/native"
)

const (
	pageID    = "apps.page"
	keyEnv    = "OPENCODE_API_KEY"
	goKeyEnv  = "OPENCODE_GO_KEY"
	keychain  = "hako"
	keySecret = "api_key"
)

// Plugin holds the user's apps. Its fields belong to the UI thread.
type Plugin struct {
	ctx    *kernel.Context
	host   shell.Host
	store  store.Store
	client *llm.Client

	apps     []*app // the latest first
	open     *app   // nil for the page that starts a new one
	draft    string // of the request for a new one
	focus    bool   // give the draft the focus
	deleting *app   // the user is asked about it

	baseURL    *kernel.Setting[string]
	model      *kernel.Setting[string]
	urlDraft   string
	modelDraft string
	keyDraft   string
	key        string // from the environment or the Keychain
	keyFromEnv string
	keyTask    kernel.Task
	testTask   kernel.Task
	testing    bool
	tested     string // how the last test went, or ""
	testFailed bool
}

// New returns the plugin.
func New() kernel.Plugin { return &Plugin{client: llm.NewClient()} }

// Manifest describes the plugin.
func (*Plugin) Manifest() kernel.Manifest {
	return kernel.Manifest{ID: "apps", Title: "Apps", Locked: true,
		Description: "Builds apps from a description, and keeps them.", Requires: []kernel.Named{shell.HostKey}}
}

// Setup loads the apps and adds the page, the commands and the settings.
func (p *Plugin) Setup(c *kernel.Context) error {
	p.ctx, p.host = c, kernel.Require(c, shell.HostKey)
	if dir := p.host.DataDir(); dir != "" {
		p.store.Dir = filepath.Join(dir, "apps")
	}
	p.baseURL = kernel.NewSetting(c, "base-url", "")
	p.model = kernel.NewSetting(c, "model", "")
	p.urlDraft, p.modelDraft = p.baseURL.Get(), p.model.Get()

	list, err := p.store.List()
	for _, a := range list {
		loaded := &app{App: a}
		p.apps = append(p.apps, loaded)
		p.arm(loaded)
	}
	if err != nil {
		c.Post(func() { p.tell("Couldn't load some of your apps", err) })
	}
	if len(p.apps) > 0 {
		p.show(p.apps[0])
	}
	p.focus = p.open == nil

	kernel.Contribute(c, shell.Pages, pageID, 0, shell.Page{Title: p.title, Render: p.page})
	kernel.Contribute(c, shell.TitleBar, "apps.settings", 0, shell.View{Render: p.titleBar})
	kernel.Contribute(c, settings.Sections, "apps.model", 10, settings.Section{
		Title: "AI model", Description: "The model that writes your apps.", Render: p.settings})
	kernel.Contribute(c, kernel.Commands, "apps.new", 0, kernel.Command{
		Title: "New App", Menu: "File", Keys: []string{"cmd+n"}, Run: p.startNew})
	kernel.Contribute(c, kernel.Commands, "apps.send", 1, kernel.Command{
		Title: "Build or Change App", Menu: "File", Keys: []string{"cmd+enter"}, Run: p.submit})
	c.OnDispose(p.saveAll)
	p.loadKey()
	return nil
}

func (p *Plugin) title() string {
	if p.open != nil {
		return p.open.Title
	}
	return "New app"
}

func (p *Plugin) tell(title string, err error) {
	p.host.Toast(ui.Toast{Title: title, Description: err.Error(), Type: native.ToastError})
}

func environmentKey() (string, string) {
	for _, name := range []string{keyEnv, goKeyEnv} {
		if key := strings.TrimSpace(os.Getenv(name)); key != "" {
			return key, name
		}
	}
	return "", ""
}

// loadKey takes the API key from the environment. Without one there it asks the
// Keychain, which may have macOS ask the user.
func (p *Plugin) loadKey() {
	if p.key, p.keyFromEnv = environmentKey(); p.key != "" {
		return
	}
	if !mygo.App.IsReady() { // in a test
		return
	}
	kernel.Go(p.ctx, &p.keyTask, func(context.Context) (string, error) {
		raw, err := mygo.Secrets.Service(keychain).Get(keySecret)
		return strings.TrimSpace(string(raw)), err
	}, func(key string, err error) {
		switch {
		case err == nil && p.key == "":
			p.key, p.keyDraft = key, key
		case err != nil && !errors.Is(err, mygo.ErrSecretNotFound):
			p.tell("Couldn't read your API key", err)
		}
	})
}

func (p *Plugin) saveKey() {
	key := strings.TrimSpace(p.keyDraft)
	if mygo.App.IsReady() {
		secrets := mygo.Secrets.Service(keychain)
		var err error
		if key != "" {
			err = secrets.Set(keySecret, []byte(key))
		} else if err = secrets.Delete(keySecret); errors.Is(err, mygo.ErrSecretNotFound) {
			err = nil
		}
		if err != nil {
			p.tell("Couldn't save your API key", err)
			return
		}
	}
	p.key, p.keyDraft, p.keyFromEnv, p.tested = key, key, "", ""
	if key == "" {
		p.key, p.keyFromEnv = environmentKey()
	}
	p.host.Toast(ui.Toast{Title: "API key saved", Type: native.ToastSuccess})
}

// The Go-specific credential must stay with OpenCode Go when switching providers.
func (p *Plugin) providerKey() string {
	if p.keyFromEnv == goKeyEnv && llm.Endpoint(p.baseURL.Get()) != llm.Endpoint(llm.DefaultBaseURL) {
		return ""
	}
	return p.key
}

func (p *Plugin) builder() builder.Builder {
	return builder.Builder{Client: p.client, BaseURL: p.baseURL.Get(), APIKey: p.providerKey(), Model: p.model.Get()}
}

// needsKey reports that no app can be built before the user adds a key.
func (p *Plugin) needsKey() bool { return p.providerKey() == "" && !llm.IsLocalURL(p.baseURL.Get()) }

func (p *Plugin) testModel() {
	if p.testing {
		return
	}
	p.testing, p.tested = true, ""
	b := p.builder()
	kernel.Go(p.ctx, &p.testTask, func(ctx context.Context) (int, error) {
		return b.Client.TestConnection(ctx, b.BaseURL, b.APIKey, b.Model)
	}, func(_ int, err error) {
		p.testing, p.testFailed, p.tested = false, err != nil, "It works."
		if err != nil {
			p.tested = errorText(err)
		}
	})
}

func errorText(err error) string {
	switch {
	case errors.Is(err, builder.ErrNoApp):
		return "That didn't turn into an app. Try again, or say more about what it should do."
	case errors.Is(err, builder.ErrNoChange):
		return "That changed nothing. Try saying it in another way."
	case errors.Is(err, llm.ErrMissingKey):
		return "Hako needs an API key. Add one in Settings, under AI model."
	case errors.Is(err, llm.ErrInvalidKey):
		return "The provider refused your API key. Check it in Settings, under AI model."
	}
	return err.Error()
}
