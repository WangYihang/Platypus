package cli

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type loginCmd struct {
	Server     string `arg:"" name:"url" help:"Server URL, e.g. https://platypus.example.com."`
	Profile    string `complete:"profile" placeholder:"NAME" help:"Name of the sign-in, to have several. Default: the name of the server."`
	TokenStdin bool   `help:"Read a personal access token (pat_...) from the standard input, in place of a code."`
	CA         string `name:"ca" placeholder:"FILE" help:"PEM file of a CA to trust for the server's certificate, in addition to the system roots. It is kept with the sign-in."`
}

func (c *loginCmd) Run(rc *runContext) error {
	a, ca, err := c.account()
	if err != nil {
		return err
	}
	store, err := profile.Open()
	if err != nil {
		return err
	}
	p := profile.Profile{Server: a.server, CA: string(ca)}
	if c.TokenStdin {
		err = a.readToken(rc, &p)
	} else {
		err = a.exchangeCode(rc, &p)
	}
	if err != nil {
		return err
	}
	if err := c.keep(rc, store, a, &p); err != nil {
		if p.Made {
			a.discard(rc)
		}
		return err
	}
	return nil
}

// keep stores the sign-in, and ends the one it replaces.
func (c *loginCmd) keep(rc *runContext, store *profile.Store, a *account, p *profile.Profile) error {
	client, err := a.client()
	if err != nil {
		return err
	}
	res, err := client.API().ListProjects(rc)
	if err != nil {
		return err
	}
	name := cmp.Or(c.Profile, hostOf(a.server))
	former := formerToken(store, name, a)
	if err := keepTerminals(rc, store, name, p); err != nil {
		return err
	}
	keepProject(store, name, p, res.Projects)
	noKeyStore, err := store.SignIn(name, *p, a.token)
	if err != nil {
		return err
	}
	if former != nil {
		if err := former.API().Logout(rc); err != nil && !api.IsCode(err, api.CodeUnauthenticated) {
			rc.say("The access token of the last sign-in could not be revoked: %s. Revoke it in the web UI under Account → Tokens.", explain(err))
		}
	}
	rc.say("%s", signedIn(p, name))
	if noKeyStore != nil {
		rc.say("This computer has no key store that works (%s). The access token is in %s, which only you can read.", noKeyStore, store.TokenFile())
	}
	rc.say("%s", projectChoice(p, res.Projects))
	return nil
}

// discard revokes a token that was made and could not be kept: nobody would
// know of it, and it is valid for months. It does so after Ctrl+C too.
func (a *account) discard(rc *runContext) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(rc), 10*time.Second)
	defer cancel()
	client, err := a.client(api.WithRetries(0))
	if err == nil {
		err = client.API().Logout(ctx)
	}
	if err != nil {
		rc.say("The new access token could not be revoked: %s. Revoke it in the web UI under Account → Tokens.", explain(err))
	}
}

func (c *loginCmd) account() (*account, []byte, error) {
	server, err := serverURL(c.Server)
	if err != nil {
		return nil, nil, err
	}
	var ca []byte
	if c.CA != "" {
		if ca, err = os.ReadFile(c.CA); err != nil {
			return nil, nil, usagef("--ca: %w", err)
		}
	}
	tr, err := newTransport(ca)
	return &account{server: server, transport: tr}, ca, err
}

func hostOf(server string) string {
	u, err := url.Parse(server)
	if err != nil {
		return server
	}
	return u.Host
}

// exchangeCode signs in with a code of the web UI.
func (a *account) exchangeCode(rc *runContext, p *profile.Profile) error {
	code, err := a.codeFromPage(rc, url.Values{"name": {tokenName()}})
	if err != nil {
		return err
	}
	client, err := api.New(a.server, "", api.WithTransport(a.transport), api.WithUserAgent(userAgent))
	if err != nil {
		return err
	}
	res, err := client.ExchangeCliCode(rc, &api.ExchangeCLICodeRequest{Code: code})
	if err != nil {
		return aboutTheCode(err)
	}
	a.token = res.Token
	p.User, p.Made = res.Username, true
	p.Expires, _ = time.Parse(time.RFC3339, res.ExpiresAt)
	return nil
}

// codeFromPage has the user get a code from the page for the command line.
func (a *account) codeFromPage(rc *runContext, wanted url.Values) (string, error) {
	page := a.server + "/account/cli?" + wanted.Encode()
	if rc.terminal && openBrowser(page) {
		rc.say("Opening %s", page)
	} else {
		rc.say("Open this page and get a code: %s", page)
	}
	return askCode(rc, a.server)
}

// aboutTheCode is err of a code that was sent, in the words of the server: it is
// not about a token.
func aboutTheCode(err error) error {
	if e, ok := errors.AsType[*api.Error](err); ok && e.Code != "" {
		return &explained{e.Message, err}
	}
	return err
}

// tokenName is how the list of tokens in the web UI shows the sign-in.
func tokenName() string {
	name := "platypus-cli"
	if computer, err := os.Hostname(); err == nil {
		name += " on " + computer
	}
	return name
}

// readToken signs in with a token that exists.
func (a *account) readToken(rc *runContext, p *profile.Profile) error {
	line, err := bufio.NewReader(io.LimitReader(rc.in, 4096)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	a.token = strings.TrimSpace(line)
	id, _, ok := strings.Cut(a.token, ".")
	if !ok || !strings.HasPrefix(id, "pat_") {
		return usagef("the standard input has no personal access token (pat_...)")
	}
	client, err := a.client()
	if err != nil {
		return err
	}
	token, err := client.API().GetPAT(rc, id)
	if err != nil {
		return err
	}
	p.Expires, _ = time.Parse(time.RFC3339, token.ExpiresAt)
	return nil
}

// formerToken is a client with the token that the profile has now, if login
// made that. Nobody needs it once the new one is stored.
func formerToken(store *profile.Store, name string, a *account) *platypus.Client {
	old, err := store.Get(name)
	if err != nil || !old.Made {
		return nil
	}
	former, err := (&connection{Profile: given(name)}).account()
	if err != nil || former.token == a.token {
		return nil
	}
	if sameServer(former.server, a.server) {
		former.transport = a.transport // its certificate may be a new one
	}
	client, err := former.client()
	if err != nil {
		return nil
	}
	return client
}

// keepTerminals leaves the sign-in for terminals to a profile that is of the same
// user again. Another one gets none: that of the last user ends.
func keepTerminals(rc *runContext, store *profile.Store, name string, p *profile.Profile) error {
	old, err := store.Get(name)
	if err != nil || old.Terminals == "" {
		return nil
	}
	if p.User != "" && p.User == old.User && sameServer(p.Server, old.Server) {
		p.Terminals = old.Terminals
		return nil
	}
	a, err := (&connection{Profile: given(name)}).account()
	if err != nil {
		return err
	}
	if err := a.endTerminals(rc, true); err != nil {
		rc.say("The sign-in for terminals of %s could not be ended: %s. End it in the web UI under Account → Command line.", old.User, explain(err))
	}
	_, err = store.SetTerminals(name, "")
	return err
}

// endTerminals ends the sign-in for terminals of the profile. The terminals that
// it had last end with it, so it asks first, unless yes.
func (a *account) endTerminals(rc *runContext, yes bool) error {
	m, err := a.signInForTerminals()
	if err != nil || m == nil {
		return err
	}
	open, err := m.list(rc)
	if api.IsCode(err, api.CodeUnauthenticated) {
		return nil
	}
	if err != nil {
		return err
	}
	var ending []string
	for i := range open {
		if open[i].Mine {
			ending = append(ending, shortID(open[i].ID)+" on "+open[i].Host)
		}
	}
	if len(ending) > 0 && !yes && rc.terminal {
		if err := rc.confirm(fmt.Sprintf("%s still open, used here last, and signing out ends %s: %s. Sign out?", stillOpen(len(ending)), map[bool]string{true: "it", false: "them"}[len(ending) == 1], strings.Join(ending, ", "))); err != nil {
			return err
		}
	}
	return m.end(rc)
}

func stillOpen(terminals int) string {
	if terminals == 1 {
		return "1 terminal is"
	}
	return fmt.Sprintf("%d terminals are", terminals)
}

// keepProject sets the project: the only one, or that of the last sign-in.
func keepProject(store *profile.Store, name string, p *profile.Profile, all []api.ProjectResponse) {
	old, _ := store.Get(name)
	if i := slices.IndexFunc(all, func(x api.ProjectResponse) bool { return len(all) == 1 || x.ID == old.Project }); i >= 0 {
		p.Project, p.ProjectName = all[i].ID, all[i].Name
	}
}

func signedIn(p *profile.Profile, name string) string {
	text := "Signed in to " + p.Server
	if p.User != "" {
		text += " as " + p.User
	}
	if !p.Expires.IsZero() {
		text += " until " + p.Expires.Local().Format("2 January 2006")
	}
	return fmt.Sprintf("%s. Profile: %s", text, name)
}

func projectChoice(p *profile.Profile, all []api.ProjectResponse) string {
	switch {
	case len(all) == 0:
		return "You are in no project yet. An administrator can add you to one."
	case len(all) == 1:
		return fmt.Sprintf("Project: %s (the only one)", p.ProjectName)
	case p.Project != "":
		return fmt.Sprintf("Project: %s", p.ProjectName)
	}
	names := make([]string, len(all))
	for i, x := range all {
		names[i] = x.Name
	}
	return "Choose a project with platypus-cli project use NAME: " + strings.Join(names, ", ")
}

type logoutCmd struct {
	Profile string `env:"PLATYPUS_PROFILE" complete:"profile" placeholder:"NAME" help:"The sign-in to end; without it the one in use."`
	Yes     bool   `short:"y" help:"Do not ask about terminals that end with it."`
}

func (c *logoutCmd) Run(rc *runContext) error {
	store, err := profile.Open()
	if err != nil {
		return err
	}
	name := cmp.Or(c.Profile, store.Current())
	if name == "" {
		return errNotSignedIn
	}
	p, err := store.Get(name)
	if err != nil {
		return err
	}
	a, err := (&connection{Profile: given(name)}).account()
	if err != nil {
		return err
	}
	if err := a.endTerminals(rc, c.Yes); err != nil {
		return err
	}
	if p.Made {
		if err := revoke(rc, name); err != nil {
			return fmt.Errorf("the access token was not revoked, so you are still signed in (platypus-cli profile remove %s only forgets it): %w", name, err)
		}
	}
	if err := store.Remove(name); err != nil {
		return err
	}
	rc.say("Signed out of %s.", p.Server)
	if !p.Made {
		rc.say("The access token is still valid, as login did not make it. Revoke it in the web UI under Account → Tokens.")
	}
	return nil
}

// revoke ends the token of a profile. One that is not valid any more is fine.
func revoke(ctx context.Context, name string) error {
	client, err := (&connection{Profile: given(name)}).client()
	if err != nil {
		return err
	}
	if err := client.API().Logout(ctx); !api.IsCode(err, api.CodeUnauthenticated) {
		return err
	}
	return nil
}
