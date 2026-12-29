package cli

import (
	"time"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
)

type profileCmd struct {
	List   profileListCmd   `cmd:"" help:"List the profiles."`
	Use    profileUseCmd    `cmd:"" help:"Use a profile from now on."`
	Remove profileRemoveCmd `cmd:"" help:"Forget a profile and its access token, without asking the server."`
}

// profileView is a profile as --json shows it.
type profileView struct {
	Name    string `json:"name"`
	Server  string `json:"server"`
	User    string `json:"user,omitzero"`
	Project string `json:"project,omitzero"`
	// ExpiresAt is the end of the token.
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	// TokenIn is key_store or file.
	TokenIn string `json:"token_in"`
	InUse   bool   `json:"in_use"`
}

func newProfileView(store *profile.Store, name string) (profileView, error) {
	p, err := store.Get(name)
	if err != nil {
		return profileView{}, err
	}
	v := profileView{
		Name: name, Server: p.Server, User: p.User, Project: p.ProjectName,
		ExpiresAt: p.Expires, TokenIn: "key_store", InUse: store.Current() == name,
	}
	if p.InFile {
		v.TokenIn = "file"
	}
	return v, nil
}

type profileListCmd struct{ jsonFlag }

func (*profileListCmd) Run(rc *runContext) error {
	store, err := profile.Open()
	if err != nil {
		return err
	}
	var rows []profileView
	for _, name := range store.Names() {
		v, err := newProfileView(store, name)
		if err != nil {
			return err
		}
		rows = append(rows, v)
	}
	return show(rc, rows, "No profiles. Sign in with platypus-cli login.",
		[]string{"NAME", "IN USE", "SERVER", "USER", "PROJECT", "UNTIL"},
		func(v profileView) []string {
			return []string{v.Name, yes(v.InUse), v.Server, v.User, v.Project, when(v.ExpiresAt)}
		})
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return ""
}

type profileUseCmd struct {
	Name string `arg:"" complete:"profile" help:"Name of the profile."`
}

func (c *profileUseCmd) Run(*runContext) error {
	store, err := profile.Open()
	if err != nil {
		return err
	}
	return store.Use(c.Name)
}

type profileRemoveCmd struct {
	Name string `arg:"" complete:"profile" help:"Name of the profile."`
}

func (c *profileRemoveCmd) Run(rc *runContext) error {
	store, err := profile.Open()
	if err != nil {
		return err
	}
	p, _ := store.Get(c.Name)
	if err := store.Remove(c.Name); err != nil {
		return err
	}
	rc.say("The access token was forgotten, not revoked. Revoke it in the web UI under Account → Tokens.")
	if p.Terminals != "" {
		rc.say("So was the sign-in for terminals, which ends by itself in a day. End it now under Account → Command line.")
	}
	return nil
}

type statusCmd struct {
	jsonFlag
	connection
}

func (c *statusCmd) Run(rc *runContext) error {
	a, err := c.account()
	if err != nil {
		return err
	}
	v := profileView{Server: a.server, Project: a.project, TokenIn: "environment"}
	if a.profile != "" {
		store, err := profile.Open()
		if err != nil {
			return err
		}
		if v, err = newProfileView(store, a.profile); err != nil {
			return err
		}
	}
	if a.token == "" {
		return errNotSignedIn
	}
	client, err := a.client()
	if err != nil {
		return err
	}
	if _, err := client.API().ListProjects(rc); err != nil {
		return err
	}
	return showFields(rc, v, [][]string{
		{"Server", v.Server}, {"User", v.User}, {"Project", v.Project}, {"Profile", v.Name}, {"Signed in until", when(v.ExpiresAt)},
		{"Access token", map[string]string{"key_store": "in the key store", "file": "in a file", "environment": "from the environment"}[v.TokenIn]},
	})
}
