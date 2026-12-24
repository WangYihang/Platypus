package operations

import (
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/storage"
)

func (s *Service) registerHardware() {
	kind := storage.InventoryKindHardware
	s.GetHostHardware = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostHardwareItems = define(s, auditSpec(kind, "list", "list"), listAuditItems(s, kind, hardware.Types(), (*hardware.Part).Texts))
	s.RefreshHostHardware = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
}
