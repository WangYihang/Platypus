package cli

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// withdrawn are the hosts that keep a version which the index has withdrawn.
func (p *installPlan) withdrawn() []plannedHost {
	return slices.DeleteFunc(p.with(present), func(h plannedHost) bool { return h.WithdrawnReason == "" })
}

// reasonOf is why a version was withdrawn, to go on after it in a sentence.
func reasonOf(s string) string { return strings.TrimRight(cut(s, 200), ".") }

// shellSafe is what a command to copy may hold: hosts choose their names.
var shellSafe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// replace is the command that puts the offered version on the hosts that keep a
// withdrawn one, "" if there are none.
func (p *installPlan) replace() string {
	hosts := p.withdrawn()
	if len(hosts) == 0 || !shellSafe.MatchString(p.info.PluginID) || !shellSafe.MatchString(p.info.Version) {
		return ""
	}
	cmd := fmt.Sprintf("platypus-cli plugin install %s --version %s", p.info.PluginID, p.info.Version)
	for _, h := range hosts {
		name := hostName(h.HostResponse)
		if !shellSafe.MatchString(name) {
			name = h.ID
		}
		cmd += " --host " + name
	}
	return cmd
}

// onlyWithdrawn is the error for a plugin that hosts of the project have but
// that has no version left to install; nil if name is no such plugin.
func onlyWithdrawn(ctx context.Context, client *platypus.Client, project, name string) error {
	q := &api.PluginUpdatesQuery{}
	for {
		page, err := client.API().PluginUpdates(ctx, project, q)
		if err != nil {
			return nil // it was only a second look
		}
		for _, u := range page.Plugins {
			if strings.HasSuffix("."+u.PluginID, "."+name) && len(u.WithdrawnHosts) > 0 {
				return noneLeft(&u)
			}
		}
		if page.NextCursor == "" {
			return nil
		}
		q.Cursor = page.NextCursor
	}
}

func noneLeft(u *api.PluginUpdate) error {
	var what, on []string
	for _, v := range u.Installed {
		if v.WithdrawnReason != "" {
			what = append(what, fmt.Sprintf("%s was withdrawn (%s)", cut(v.Version, 100), reasonOf(v.WithdrawnReason)))
		}
	}
	for _, h := range u.WithdrawnHosts {
		on = append(on, cut(h.Name, 100))
	}
	return &exitError{exitNotAll, errors.New(printable(fmt.Sprintf(
		"%s %s, and there is no other version. Uninstall it in the web UI, under Plugins of the host. It is on %s",
		u.PluginID, strings.Join(what, ", "), strings.Join(on, ", "))))}
}
