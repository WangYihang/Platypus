package cli

import (
	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type projectCmd struct {
	List projectListCmd `cmd:"" help:"List the projects that you can see."`
	Use  projectUseCmd  `cmd:"" help:"Use a project from now on."`
}

type projectListCmd struct {
	jsonFlag
	connection
}

func (c *projectListCmd) Run(rc *runContext) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	res, err := client.API().ListProjects(rc)
	if err != nil {
		return err
	}
	inUse := ""
	if len(res.Projects) > 0 {
		inUse, _ = client.ProjectID(rc) // none is chosen yet: no error here
	}
	return show(rc, res.Projects, "You are in no project yet.", []string{"NAME", "IN USE", "ID"},
		func(p api.ProjectResponse) []string { return []string{p.Name, yes(p.ID == inUse), p.ID} })
}

type projectUseCmd struct {
	Name    string `arg:"" help:"Name or ID of the project."`
	Profile string `env:"PLATYPUS_PROFILE" complete:"profile" placeholder:"NAME" help:"The sign-in to change; without it the one in use."`
}

func (c *projectUseCmd) Run(rc *runContext) error {
	conn := connection{Profile: given(c.Profile), Project: given(c.Name)}
	a, err := conn.account()
	if err != nil {
		return err
	}
	client, err := a.client()
	if err != nil {
		return err
	}
	id, err := client.ProjectID(rc)
	if err != nil {
		return err
	}
	res, err := client.API().ListProjects(rc) // for its name; reading the project itself takes a permission
	if err != nil {
		return err
	}
	store, err := profile.Open()
	if err != nil {
		return err
	}
	p, err := store.Get(a.profile)
	if err != nil {
		return err
	}
	for _, x := range res.Projects {
		if x.ID == id {
			p.Project, p.ProjectName = x.ID, x.Name
		}
	}
	if err := store.Update(a.profile, p); err != nil {
		return err
	}
	rc.say("Project: %s", p.ProjectName)
	return nil
}
