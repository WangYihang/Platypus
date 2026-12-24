package platypus

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// project is the one a Client works with. Its ID is looked up once.
type project struct {
	name string // or ID; empty for the only one

	mu sync.Mutex
	id string
}

// Projects are the names of the projects that the token sees.
func (c *Client) Projects(ctx context.Context) ([]string, error) {
	res, err := c.api.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(res.Projects))
	for _, p := range res.Projects {
		names = append(names, p.Name)
	}
	return names, nil
}

// Project is the same client for another project, by name or ID. Whether there
// is one shows at the first call.
func (c *Client) Project(name string) *Client {
	return &Client{api: c.api, address: c.address, project: &project{name: name}}
}

// ProjectID is the ID of the client's project, for the operations of API.
func (c *Client) ProjectID(ctx context.Context) (string, error) {
	p := c.project
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.id != "" {
		return p.id, nil
	}
	res, err := c.api.ListProjects(ctx)
	if err != nil {
		return "", err
	}
	found, err := pickProject(res.Projects, p.name)
	if err != nil {
		return "", err
	}
	p.id = found
	return p.id, nil
}

func pickProject(all []api.ProjectResponse, name string) (string, error) {
	var ids, texts []string
	for _, p := range all {
		if name == "" || p.ID == name || p.Name == name || p.Slug == name {
			ids = append(ids, p.ID)
			texts = append(texts, fmt.Sprintf("%s (%s)", p.Name, p.ID))
		}
	}
	switch {
	case len(ids) == 1:
		return ids[0], nil
	case len(ids) == 0 && name == "":
		return "", fmt.Errorf("project: %w: the token sees none", ErrNotFound)
	case len(ids) == 0:
		return "", fmt.Errorf("project %q: %w", name, ErrNotFound)
	case name == "":
		return "", fmt.Errorf("project: %w: name one of %s", ErrAmbiguous, strings.Join(texts, ", "))
	}
	return "", fmt.Errorf("project %q: %w: use the ID of one of %s", name, ErrAmbiguous, strings.Join(texts, ", "))
}
