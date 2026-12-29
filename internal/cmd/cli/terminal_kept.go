package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// The terminals of a user that go on without a connection. An access token
// opens none, so the user signs in for them (docs/design/terminal-cli.md).

var errNoTerminalSignIn = errors.New("your open terminals need a sign-in of their own, which an access token is not: use platypus-cli terminal list in a terminal, with a sign-in of platypus-cli login")

// terminalSignIn is that of a profile.
type terminalSignIn struct {
	client *platypus.Client
}

func (a *account) terminalsWith(token string) (*terminalSignIn, error) {
	as := *a
	as.token = token
	client, err := as.client()
	return &terminalSignIn{client}, err
}

// signInForTerminals is the one that the profile has, or nil.
func (a *account) signInForTerminals() (*terminalSignIn, error) {
	if a.profile == "" {
		return nil, nil
	}
	store, err := profile.Open()
	if err != nil {
		return nil, err
	}
	token, err := store.TerminalsToken(a.profile)
	if err != nil || token == "" {
		return nil, err
	}
	return a.terminalsWith(token)
}

func (m *terminalSignIn) list(ctx context.Context) ([]api.KeptTerminal, error) {
	res, err := m.client.API().ListTerminals(ctx)
	if err != nil {
		return nil, err
	}
	return res.Terminals, nil
}

// end signs out. One that is over already is fine.
func (m *terminalSignIn) end(ctx context.Context) error {
	if err := m.client.API().Logout(ctx); !api.IsCode(err, api.CodeUnauthenticated) {
		return err
	}
	return nil
}

// terminals are those that are open. It asks the user to sign in for them if
// they did not yet, or if that is over.
func (a *account) terminals(rc *runContext) (*terminalSignIn, []api.KeptTerminal, error) {
	m, err := a.signInForTerminals()
	if err != nil {
		return nil, nil, err
	}
	if m != nil {
		open, err := m.list(rc)
		if !api.IsCode(err, api.CodeUnauthenticated) {
			return m, open, err
		}
	}
	if m, err = a.askForTerminals(rc); err != nil {
		return nil, nil, err
	}
	open, err := m.list(rc)
	return m, open, err
}

// askForTerminals signs in with a code of the web UI, and keeps that.
func (a *account) askForTerminals(rc *runContext) (*terminalSignIn, error) {
	if a.profile == "" || !rc.terminal {
		return nil, errNoTerminalSignIn
	}
	rc.say("Your open terminals need a sign-in of their own.")
	code, err := a.codeFromPage(rc, url.Values{"for": {"terminals"}, "name": {tokenName()}})
	if err != nil {
		return nil, err
	}
	client, err := api.New(a.server, "", api.WithTransport(a.transport), api.WithUserAgent(userAgent))
	if err != nil {
		return nil, err
	}
	res, err := client.ExchangeTerminalCode(rc, &api.ExchangeCLICodeRequest{Code: code})
	if e, ok := errors.AsType[*api.Error](err); ok && (e.Status == http.StatusNotFound || e.Status == http.StatusMethodNotAllowed) {
		return nil, &explained{"the server is older than this platypus-cli, and has no sign-in for terminals", err}
	}
	if err != nil {
		return nil, aboutTheCode(err)
	}
	m, err := a.terminalsWith(res.Token)
	if err != nil {
		return nil, err
	}
	if err := a.keepTerminals(rc, res); err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(rc), 10*time.Second)
		defer cancel()
		return nil, errors.Join(err, m.end(ctx))
	}
	return m, nil
}

func (a *account) keepTerminals(rc *runContext, res *api.TerminalSignInResponse) error {
	store, err := profile.Open()
	if err != nil {
		return err
	}
	p, err := store.Get(a.profile)
	if err != nil {
		return err
	}
	if p.User != "" && p.User != res.Username {
		return &exitError{exitRefused, fmt.Errorf("the code is of %s, but the profile %s is of %s: sign in to the web UI as %s", res.Username, a.profile, p.User, p.User)}
	}
	noKeyStore, err := store.SetTerminals(a.profile, res.Token)
	if noKeyStore != nil && err == nil {
		rc.say("This computer has no key store that works (%s). The sign-in is in %s, which only you can read.", noKeyStore, store.TokenFile())
	}
	return err
}

// shortID is enough of the ID of a terminal to name it.
func shortID(id string) string { return id[:min(8, len(id))] }

func where(t *api.KeptTerminal) string {
	if t.Container != "" {
		return t.Container + " on " + t.Host
	}
	return t.Host
}

type terminalListCmd struct {
	jsonFlag
	connection
}

func (*terminalListCmd) Help() string {
	return "Those of all projects that go on without a connection: the ones of the web UI, and of terminal HOST --keep."
}

func (c *terminalListCmd) Run(rc *runContext) error {
	a, err := c.account()
	if err != nil {
		return err
	}
	_, open, err := a.terminals(rc)
	if err != nil {
		return err
	}
	return show(rc, open, "No open terminals.",
		[]string{"ID", "HOST", "CONTAINER", "SHELL", "TITLE", "SINCE", "ON A DEVICE"},
		func(t api.KeptTerminal) []string {
			on := "yes"
			if t.DetachedAtMs != 0 {
				on = "no, since " + when(time.UnixMilli(t.DetachedAtMs))
			}
			return []string{shortID(t.ID), t.Host, t.Container, t.Shell, t.Title, when(time.UnixMilli(t.StartedAtMs)), on}
		})
}

// oneTerminal is a terminal of the user that a command is about.
type oneTerminal struct {
	ID string `arg:"" name:"id" complete:"terminal" help:"ID of the terminal, from terminal list. The first characters are enough."`
	connection
}

func (c *oneTerminal) find(rc *runContext) (*terminalSignIn, *api.KeptTerminal, error) {
	a, err := c.account()
	if err != nil {
		return nil, nil, err
	}
	m, open, err := a.terminals(rc)
	if err != nil {
		return nil, nil, err
	}
	var found *api.KeptTerminal
	for i := range open {
		if c.ID == "" || !strings.HasPrefix(open[i].ID, c.ID) {
			continue
		}
		if found != nil {
			return nil, nil, usagef("several of your terminals begin with %s: give more of the ID", c.ID)
		}
		found = &open[i]
	}
	if found == nil {
		return nil, nil, &exitError{exitNotFound, fmt.Errorf("none of your open terminals is %q: platypus-cli terminal list shows them", c.ID)}
	}
	return m, found, nil
}

type terminalAttachCmd struct{ oneTerminal }

func (*terminalAttachCmd) Help() string {
	return "If it is open on another device, that one gives it up. The exit code is that of the shell, 0 when you leave it, and 7 when another device takes it."
}

// readFirst is how long the key to leave can be read before the screen of the
// terminal comes.
const readFirst = time.Second

func (c *terminalAttachCmd) Run(rc *runContext) error {
	w, err := openWindow(rc)
	if err != nil {
		return err
	}
	m, k, err := c.find(rc)
	if err != nil {
		return err
	}
	w.kept = shortID(k.ID)
	rc.say("Terminal %s, %s. To leave it and let it go on, press Ctrl+] three times.", w.kept, where(k))
	select {
	case <-time.After(readFirst):
	case <-rc.Done():
		return rc.Err()
	}
	return w.show(rc, func(ctx context.Context, columns, rows int, onTransfer platypus.TerminalOption) (*platypus.Terminal, error) {
		return m.client.AttachTerminal(ctx, k.ProjectID, k.ID, columns, rows, onTransfer)
	})
}

// goesOn is err, the end of a terminal in the window, with how to come back if
// the shell still runs.
func (w *window) goesOn(rc *runContext, err error) error {
	back := "platypus-cli terminal attach " + w.kept
	if errors.Is(err, errLeft) {
		rc.say("You left the terminal, and it goes on. To come back: %s", back)
		return nil
	}
	if e, ok := errors.AsType[*platypus.TerminalError](err); ok && e.Code == endTaken {
		return &explained{"another device has the terminal now, and it goes on. To take it back: " + back, err}
	}
	if errors.Is(err, errConnectionLost) {
		return &explained{"the connection broke, and the terminal goes on. To come back: " + back, err}
	}
	return err
}

type terminalEndCmd struct{ oneTerminal }

func (c *terminalEndCmd) Run(rc *runContext) error {
	m, k, err := c.find(rc)
	if err != nil {
		return err
	}
	if err := m.client.API().CloseTerminal(rc, k.ProjectID, k.ID); err != nil {
		return err
	}
	rc.say("Ended terminal %s, %s.", shortID(k.ID), where(k))
	return nil
}
