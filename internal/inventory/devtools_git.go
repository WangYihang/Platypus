package inventory

import (
	"encoding/json"

	"github.com/WangYihang/Platypus/internal/hostfacts/devtools"
	"github.com/WangYihang/Platypus/internal/hostfacts/gitrepos"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Collectors of developer tools and Git repositories, for Linux
// only.
const (
	DeveloperToolsPluginID  = "com.platypus.sys-devtools-linux"
	GitRepositoriesPluginID = "com.platypus.sys-git-repos-linux"
)

var developerTools = &auditKind{
	kind: storage.InventoryKindDeveloperTools, plugins: map[string]string{"": DeveloperToolsPluginID}, method: "collect_devtools",
	what: "tools", view: "Developer tools",
	limits:   auditLimits{gatherLimits: defaultGatherLimits, items: 20_000, perUser: 1000},
	items:    map[string]func(json.RawMessage) (*storage.AuditItem, error){"tool": devtools.Item},
	evaluate: func([]*storage.AuditItem) []*storage.AuditFinding { return nil },
}

var gitRepositories = &auditKind{
	kind: storage.InventoryKindGitRepositories, plugins: map[string]string{"": GitRepositoriesPluginID}, method: "collect_git_repos",
	what: "repositories", view: "Repositories",
	limits:       auditLimits{gatherLimits: defaultGatherLimits, items: 20_000, perUser: 500},
	rulesVersion: gitrepos.RulesVersion,
	items:        map[string]func(json.RawMessage) (*storage.AuditItem, error){"repository": gitrepos.Item},
	evaluate:     gitrepos.Evaluate,
}
