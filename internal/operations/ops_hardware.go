package operations

import (
	"github.com/WangYihang/Platypus/internal/hardware"
	"github.com/WangYihang/Platypus/internal/storage"
)

// HostHardwareItems is one page of a host's hardware (#449).
type HostHardwareItems = AuditItems[hardware.Part]

func (s *Service) registerHardware() {
	kind := storage.InventoryKindHardware
	s.GetHostHardware = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostHardwareItems = define(s, auditSpec(kind, "list", "list"), listAuditItems(s, kind, hardware.Types(), (*hardware.Part).Texts))
	s.RefreshHostHardware = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
}
