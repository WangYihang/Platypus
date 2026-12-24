package operations

import (
	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/storage"
)

func (s *Service) registerServices() {
	kind := storage.InventoryKindServices
	s.GetHostServices = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostServices = define(s, auditSpec(kind, "list", "list"), listAuditItems(s, kind, hostservices.Types, (*hostservices.Service).Texts))
	s.RefreshHostServices = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
}
