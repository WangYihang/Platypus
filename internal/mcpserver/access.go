package mcpserver

import (
	"slices"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/operations"
)

// What an AI agent can be given, worked out from the tool table so
// that a new tool cannot be forgotten.

// Permission is a permission that tools need.
type Permission struct {
	Slug string
	// Setting names the server flag without which no tool uses the
	// permission, "" when there is none; On is false when it is off.
	Setting string
	On      bool
}

// Presets of access, from least to most; each includes the one before.
const (
	PresetLook = "look" // projects, hosts, processes, alerts
	PresetRead = "read" // every tool that needs no server flag, but list_host_work
	PresetRun  = "run"  // and commands
)

// Preset is a named choice of permissions.
type Preset struct {
	ID     string
	Scopes []string
}

// Permissions lists the permissions the tools need, each once, in the
// order of the table. inventory:secrets is last: it is no tool's own, but
// tools show more to who has it.
func Permissions(ops *operations.Service, opts Options) []Permission {
	var out []Permission
	for _, t := range Tools(ops) {
		slug := string(t.Spec.Action)
		if t.Spec.Action == authz.Authenticated {
			continue
		}
		i := slices.IndexFunc(out, func(p Permission) bool { return p.Slug == slug })
		if i < 0 {
			out = append(out, Permission{Slug: slug, Setting: t.Gate, On: t.Enabled == nil || t.Enabled(opts)})
		} else if t.Gate == "" {
			out[i].Setting, out[i].On = "", true
		}
	}
	return append(out, Permission{
		Slug: string(authz.InventorySecrets), Setting: valuesGate, On: opts.AllowSecretValues,
	})
}

// Presets lists the presets of access.
func Presets(ops *operations.Service) []Preset {
	look := []string{string(authz.HostsRead)}
	var read []string
	for _, p := range Permissions(ops, Options{}) {
		// activity:read opens the whole activity log: somebody has to choose it.
		if p.Setting == "" && p.Slug != string(authz.ActivityRead) {
			read = append(read, p.Slug)
		}
	}
	return []Preset{
		{ID: PresetLook, Scopes: look},
		{ID: PresetRead, Scopes: read},
		{ID: PresetRun, Scopes: append(slices.Clone(read), string(authz.HostsExec))},
	}
}
