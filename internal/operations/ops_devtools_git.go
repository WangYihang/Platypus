package operations

import (
	"github.com/WangYihang/Platypus/internal/hostfacts/devtools"
	"github.com/WangYihang/Platypus/internal/hostfacts/gitrepos"
	"github.com/WangYihang/Platypus/internal/storage"
)

func (s *Service) registerDeveloperTools() {
	kind := storage.InventoryKindDeveloperTools
	s.GetHostDeveloperTools = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostDeveloperTools = define(s, auditSpec(kind, "list", "list"), listAuditItems(s, kind, devtools.Tools, (*devtools.Tool).Texts))
	s.RefreshHostDeveloperTools = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
}

func (s *Service) registerGitRepositories() {
	kind := storage.InventoryKindGitRepositories
	s.GetHostGitRepositories = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostGitRepositories = define(s, auditSpec(kind, "list", "list"), listAuditItems(s, kind, gitrepos.Types, (*gitrepos.Repository).Texts))
	s.RefreshHostGitRepositories = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
}
