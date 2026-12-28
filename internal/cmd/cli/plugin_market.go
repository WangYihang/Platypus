package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/pkg/version"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// The sources of a plugin that is installed by name, as the API calls them.
const (
	fromMarketplace = "marketplace"
	fromServer      = "system" // it comes with the server
)

// offer is a plugin that can be installed by name.
type offer struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"` // the newest
	Author      string `json:"author"`
	Description string `json:"description"`
	Source      string `json:"source"`

	everywhere bool // the server puts it on every host by itself
}

// offers are the plugins of the marketplace with q in their name, ID or
// description, and all that come with the server. If the marketplace gives none
// because it is off, off says so.
func offers(ctx context.Context, client *platypus.Client, q string) (all []offer, off, err error) {
	found, err := client.API().SearchMarketplace(ctx, &api.SearchMarketplaceQuery{Q: q})
	if err != nil && !api.IsCode(err, api.CodeNotConfigured) {
		return nil, nil, err
	}
	if err == nil {
		for _, p := range found.Plugins {
			all = append(all, offer{p.PluginID, p.Name, p.Version, p.Author, p.Description, fromMarketplace, false})
		}
	}
	if len(all) == 0 {
		if off, err = marketplaceOff(ctx, client); err != nil {
			return nil, nil, err
		}
	}
	own, err := client.API().ListSystemPlugins(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range own.Plugins {
		all = append(all, offer{p.ID, p.Name, p.Version, p.Author, p.Description, fromServer, !p.Optional})
	}
	return all, off, nil
}

// marketplaceOff says why the server has no list of plugins, and who can change
// that; nil if it has one.
func marketplaceOff(ctx context.Context, client *platypus.Client) (off, err error) {
	s, err := client.API().MarketplaceStatus(ctx)
	switch {
	case err != nil && !api.IsCode(err, api.CodeNotConfigured):
		return nil, err
	case err == nil && s.Configured:
		return listMissing(s.Status), nil
	case err == nil && s.OfficialAvailable:
		return errors.New("the plugin directory is switched off on this server: a server admin can switch it on in the web UI, under Marketplace, with Use the official directory"), nil
	}
	return errors.New("this server has no plugin marketplace: whoever runs it can set PLATYPUS_PLUGIN_INDEX to the address of a plugin index"), nil
}

// listMissing is an error if the server did not get the list the last time.
func listMissing(status json.RawMessage) error {
	var last struct {
		Status string `json:"last_status"`
		Error  string `json:"last_error"`
	}
	_ = json.Unmarshal(status, &last) // a text before the first time
	if last.Status == "ok" {
		return nil
	}
	why := cmp.Or(last.Error, last.Status, "it has not asked for it yet")
	return fmt.Errorf("the server has no current list of plugins (%s): a server admin can press Sync index in the web UI, under Marketplace", cut(why, 200))
}

// findOffer is the plugin with this ID, or the only one with this last part of
// the ID. Anybody can choose a last part that is taken, so of two it takes none.
// The same goes for an ID that is only that part: the index does not refuse it.
func findOffer(ctx context.Context, client *platypus.Client, name string) (*offer, error) {
	all, off, err := offers(ctx, client, name)
	if err != nil {
		return nil, err
	}
	var ids []string
	var found *offer
	for i, o := range all {
		if o.ID == name && strings.Contains(name, ".") {
			found, ids = &all[i], nil
			break
		}
		if strings.HasSuffix("."+o.ID, "."+name) {
			found, ids = &all[i], append(ids, o.ID)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	switch {
	case len(ids) > 1:
		return nil, fmt.Errorf("plugin %q: %w: write the full ID of one of %s", name, platypus.ErrAmbiguous, strings.Join(ids, ", "))
	case found != nil && found.everywhere:
		return nil, fmt.Errorf("%s comes with the server, which puts it on every host by itself", found.ID)
	case found != nil:
		return found, nil
	case off != nil:
		return nil, fmt.Errorf("plugin %q does not come with the server, and %w", name, off)
	}
	return nil, fmt.Errorf("plugin %q: %w: platypus-cli plugin search lists them", name, platypus.ErrNotFound)
}

// maxVersions is how many are tried to find one that fits the hosts.
const maxVersions = 10

// versions are those to try, the newest first, or the one that is wanted.
func (o *offer) versions(ctx context.Context, client *platypus.Client, want string) ([]string, error) {
	all := []string{o.Version}
	if o.Source == fromMarketplace {
		got, err := client.API().MarketplaceVersions(ctx, o.ID)
		if err != nil {
			return nil, err
		}
		all = nil
		for _, row := range got.Versions {
			all = append(all, row.Version)
		}
	}
	if want != "" {
		for _, v := range all {
			if v == want || version.Canonical(want) != "" && version.Canonical(v) == version.Canonical(want) {
				return []string{v}, nil
			}
		}
		return nil, fmt.Errorf("%s has no version %s: %w: there is %s", o.ID, want, platypus.ErrNotFound, strings.Join(all[:min(len(all), maxVersions)], ", "))
	}
	// The index may have newer ones that it does not recommend yet.
	all = slices.DeleteFunc(all, func(v string) bool {
		return v != o.Version && (version.Compare(v, o.Version) >= 0 || version.IsPrerelease(v))
	})
	return all[:min(len(all), maxVersions)], nil
}

type pluginSearchCmd struct {
	Word string `arg:"" optional:"" help:"Only plugins with this in their name, ID or description."`
	jsonFlag
	connection
}

func (*pluginSearchCmd) Help() string {
	return "The plugins of the marketplace of the server, and those that come with the server but are not on every host. platypus-cli plugin install takes the ID, or the last part of it."
}

func (c *pluginSearchCmd) Run(rc *runContext) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	all, off, err := offers(rc, client, c.Word)
	if err != nil {
		return err
	}
	word := strings.ToLower(c.Word)
	all = slices.DeleteFunc(all, func(o offer) bool {
		return o.everywhere || o.Source == fromServer && !strings.Contains(strings.ToLower(o.Name+"\n"+o.ID+"\n"+o.Description), word)
	})
	if off != nil {
		if len(all) == 0 {
			return off
		}
		rc.say("These come with the server. Of others: %s.", off)
	}
	return show(rc, all, "No plugins.", []string{"ID", "VERSION", "BY", "DESCRIPTION"}, func(o offer) []string {
		by := cut(o.Author, 30)
		if o.Source == fromServer {
			by = "(comes with the server)"
		}
		return []string{o.ID, cut(o.Version, 30), by, cut(o.Description, 80)}
	})
}

// cut is the start of a text that a stranger may have written, in one line.
func cut(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return s
}
