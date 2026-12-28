package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/pkg/version"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// byName installs a plugin of the marketplace, or of the server, on hosts. What
// is asked about is what is installed: the server compares the digest of the
// files, and that of what an update adds.
func (c *pluginInstallCmd) byName(rc *runContext, name string) error {
	if c.Agent != "" || c.Grant != "" || c.Pubkey != "" {
		return usagef("--agent, --grant and --pubkey are for the files of a plugin, and there is no file or directory %s", name)
	}
	chosen := hostChoice{c.Host, c.Tag, c.All}
	if err := chosen.check("use --host,"); err != nil {
		return err
	}
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	o, err := findOffer(rc, client, name)
	if errors.Is(err, platypus.ErrNotFound) {
		return cmp.Or(onlyWithdrawn(rc, client, project, name), err)
	}
	if err != nil {
		return err
	}
	hosts, err := c.targets(rc, client, project, chosen)
	if err != nil {
		return err
	}
	p, err := c.plan(rc, client, project, o, hosts)
	if err != nil {
		return err
	}
	return c.install(rc, client, project, p, chosen.selector())
}

// install shows the plan, asks, and does it.
func (c *pluginInstallCmd) install(rc *runContext, client *platypus.Client, project string, p *installPlan, selector *string) error {
	where, err := c.where(rc, client, project)
	if err != nil {
		return err
	}
	text, err := p.text(where)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprint(rc.errOut, text)
	if err := p.nothingToDo(); err != nil {
		return err
	}
	get := len(p.get())
	if get == 0 {
		rc.say("There is nothing to install.")
		return follow(rc, nil, p.others())
	}
	if !c.Yes {
		if err := rc.confirm(fmt.Sprintf("Install %s %s on %s of %s?", p.info.PluginID, p.info.Version, count(get, "host"), where)); err != nil {
			return err
		}
	}
	started, err := p.start(rc, client, project, selector)
	if err != nil {
		return err
	}
	return startedTasks(rc, client, started, p.others(), c.Detach)
}

// targets are the chosen hosts with their systems.
func (c *pluginInstallCmd) targets(rc *runContext, client *platypus.Client, project string, chosen hostChoice) ([]api.HostResponse, error) {
	agents, err := chosen.agents(rc, client, project)
	if err != nil {
		return nil, err
	}
	hosts, err := listHosts(rc, client, project, &api.ListHostsQuery{Tag: c.Tag})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(hosts, func(h api.HostResponse) bool { return !slices.Contains(agents, h.AgentID) }), nil
}

// installPlan is a version and what would become of each host.
type installPlan struct {
	offer *offer
	info  *api.MarketplaceBuildInfo
	hosts []plannedHost
	// notNewest: the marketplace recommends a newer one.
	notNewest bool
}

type plannedHost struct {
	*api.HostResponse
	api.BulkInstallReply
	fate  fate
	why   string // it is left out
	unfit bool   // because it cannot run this version, but maybe another one
}

// fate is what an install would do on a host.
type fate int

const (
	leftOut fate = iota // why says it
	present             // it has this version, or a newer one
	offline
	fresh  // it does not have the plugin
	update // it has another version
)

// plan finds the newest version that all hosts can run, else the newest that
// one of them can.
func (c *pluginInstallCmd) plan(ctx context.Context, client *platypus.Client, project string, o *offer, hosts []api.HostResponse) (*installPlan, error) {
	versions, err := o.versions(ctx, client, c.Version)
	if err != nil {
		return nil, err
	}
	var best *installPlan
	for _, v := range versions {
		p, err := c.planVersion(ctx, client, project, o, v, hosts)
		if err != nil {
			return nil, refusedByName(o, err)
		}
		p.notNewest = c.Version == "" && v != o.Version
		unfit := p.unfit()
		if unfit == 0 {
			return p, nil
		}
		if best == nil || best.unfit() == len(hosts) && unfit < len(hosts) {
			best = p
		}
	}
	return best, nil
}

func (p *installPlan) unfit() int {
	n := 0
	for _, h := range p.hosts {
		if h.unfit {
			n++
		}
	}
	return n
}

func (c *pluginInstallCmd) planVersion(ctx context.Context, client *platypus.Client, project string, o *offer, v string, hosts []api.HostResponse) (*installPlan, error) {
	info, err := client.API().InspectMarketplacePlugin(ctx, o.ID, v)
	if err != nil {
		return nil, err
	}
	p := &installPlan{offer: o, info: info}
	var agents []string
	for i := range hosts {
		h := &hosts[i]
		ph := plannedHost{HostResponse: h}
		if !allows(info.OSTargets, h.OS) || !allows(info.ArchTargets, h.Arch) {
			ph.unfit, ph.why = true, fmt.Sprintf("the plugin is not for %s/%s", h.OS, h.Arch)
		} else {
			agents = append(agents, h.AgentID)
		}
		p.hosts = append(p.hosts, ph)
	}
	if len(agents) == 0 {
		return p, nil
	}
	answer, err := client.API().BulkInstallPlugin(ctx, project, p.request(agents, func(r *api.BulkInstallRequest) { r.DryRun = new(true) }))
	if err != nil {
		return nil, err
	}
	if answer.BulkInstallResponse == nil {
		return nil, fmt.Errorf("%w: no results", api.ErrNotPlatypus)
	}
	replies := map[string]api.BulkInstallReply{}
	for _, r := range answer.BulkInstallResponse.Results {
		replies[r.AgentID] = r
	}
	for i := range p.hosts {
		if h := &p.hosts[i]; h.why == "" {
			h.BulkInstallReply = replies[h.HostResponse.AgentID]
			h.FromVersion = cut(h.FromVersion, 100) // the host says it
			h.judge(info.Version, c.Version != "")
		}
	}
	return p, nil
}

// allows: a plugin that names no systems is for all, and a host whose system is
// not known yet is tried, as the server does it.
func allows(targets []string, is string) bool {
	return len(targets) == 0 || is == "" || slices.Contains(targets, is)
}

// judge takes the answer of the server. A host goes back to an older version
// only if the user named it.
func (h *plannedHost) judge(to string, named bool) {
	newer := !named && version.Compare(h.FromVersion, to) > 0
	switch h.Status {
	case "offline":
		h.fate = offline
	case "ready", "needs_approval":
		switch {
		case h.FromVersion == "":
			h.fate = fresh
		case newer, h.FromVersion == to && h.Status == "ready":
			h.fate = present
		default:
			h.fate = update
		}
	case "incompatible":
		h.unfit, h.why = true, cmp.Or(h.Error, "its agent cannot run the plugin")
		if h.Code == string(api.CodeNeedsAgentUpgrade) {
			h.why = "its agent is too old for the plugin: upgrade the agent"
		}
	default:
		h.why = cmp.Or(h.Error, h.Status, "the server says nothing about it")
	}
}

// digest names what an update adds, "" if it adds nothing.
func (h *plannedHost) digest() string {
	if h.Status == "needs_approval" && h.ScopeChange != nil {
		return h.ScopeChange.Digest
	}
	return ""
}

func (p *installPlan) with(fates ...fate) []plannedHost {
	var out []plannedHost
	for _, h := range p.hosts {
		if slices.Contains(fates, h.fate) {
			out = append(out, h)
		}
	}
	return out
}

// get are the hosts that the plugin is sent to. One that is offline fails, and
// can be tried again with the task.
func (p *installPlan) get() []plannedHost { return p.with(offline, fresh, update) }

// others are the results of the hosts that the plugin is not sent to.
func (p *installPlan) others() []execResult {
	var out []execResult
	for _, h := range p.with(present, leftOut) {
		r := execResult{Host: hostName(h.HostResponse), HostID: h.ID, State: "succeeded"}
		switch {
		case h.fate == leftOut:
			r.State, r.Error = "failed", h.why
		case h.WithdrawnReason != "":
			r.State, r.Error = "failed", fmt.Sprintf("it keeps version %s, which was withdrawn: %s", h.FromVersion, reasonOf(h.WithdrawnReason))
		}
		out = append(out, r)
	}
	return out
}

// nothingToDo is an error if no host can get the plugin now.
func (p *installPlan) nothingToDo() error {
	switch {
	case len(p.with(fresh, update, present)) > 0:
		return nil
	case len(p.with(offline)) > 0:
		return &api.Error{Code: api.CodeOffline, Message: "nothing was installed: no host that could get the plugin is online"}
	}
	return &exitError{exitNotAll, errors.New("nothing was installed: none of the hosts can run the plugin")}
}

func (p *installPlan) request(agents []string, more func(*api.BulkInstallRequest)) *api.BulkInstallRequest {
	r := &api.BulkInstallRequest{
		AgentIDs: agents, Source: p.offer.Source, PluginID: p.info.PluginID, Version: p.info.Version, BuildSHA256: &p.info.BuildSHA256,
	}
	for _, s := range p.info.Capabilities {
		r.GrantedCapabilities = append(r.GrantedCapabilities, api.CapabilityID(s.Family))
	}
	more(r)
	return r
}

// approval is what one request can carry: hosts, and the one addition that is
// approved for them, or none.
type approval struct {
	digest string
	agents []string
}

func (p *installPlan) approvals() []approval {
	byDigest := map[string][]string{}
	for _, h := range p.get() {
		byDigest[h.digest()] = append(byDigest[h.digest()], h.HostResponse.AgentID)
	}
	if plain := byDigest[""]; plain != nil && len(byDigest) > 1 { // it needs no request of its own
		delete(byDigest, "")
		first := slices.Min(slices.Collect(maps.Keys(byDigest)))
		byDigest[first] = append(byDigest[first], plain...)
	}
	var out []approval
	for _, d := range slices.Sorted(maps.Keys(byDigest)) {
		out = append(out, approval{d, byDigest[d]})
	}
	return out
}

// start starts a task for each approval.
func (p *installPlan) start(ctx context.Context, client *platypus.Client, project string, selector *string) ([]*api.BulkTaskView, error) {
	var started []*api.BulkTaskView
	for _, a := range p.approvals() {
		answer, err := client.API().BulkInstallPlugin(ctx, project, p.request(a.agents, func(r *api.BulkInstallRequest) {
			r.Async, r.Selector = new(true), selector
			if a.digest != "" {
				r.ConfirmScopeChange, r.ScopeDigest = new(true), &a.digest
			}
		}))
		if err == nil && answer.BulkTaskView == nil {
			err = fmt.Errorf("%w: no task", api.ErrNotPlatypus)
		}
		if err != nil {
			err = refusedByName(p.offer, err)
			for _, t := range started {
				err = fmt.Errorf("%w; on some of the hosts it has begun: platypus-cli task follow %s", err, t.ID)
			}
			return nil, err
		}
		started = append(started, answer.BulkTaskView)
	}
	return started, nil
}

// refusedByName explains why the server refused a plugin that has a name.
func refusedByName(o *offer, err error) error {
	switch {
	case api.IsCode(err, api.CodeBuildChanged):
		return &explained{"the server refused it: the marketplace now has other files for this version than those shown. Run the command again to see what they ask for", err}
	case api.IsCode(err, api.CodePublisherKeyConflict):
		return &explained{"the server refused it: it knows another key under the ID of the key that this plugin is signed with. Ask a server admin to look at it, under Plugin publishers", err}
	case api.IsCode(err, api.CodeNotFound), api.IsCode(err, api.CodeUpstream):
		return fmt.Errorf("%s: %w", o.ID, err)
	}
	return installRefused(err)
}

// names are those of the hosts, not more than a few.
func names(hosts []plannedHost) string {
	const most = 10
	var out []string
	for _, h := range hosts[:min(len(hosts), most)] {
		out = append(out, hostName(h.HostResponse))
	}
	if left := len(hosts) - most; left > 0 {
		out = append(out, fmt.Sprintf("and %d more", left))
	}
	return strings.Join(out, ", ")
}
