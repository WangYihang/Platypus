package operations

import (
	"time"

	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/storage"
)

// SessionView is a connection of an agent as API clients see it.
type SessionView struct {
	ID             string       `json:"id"`
	ProjectID      string       `json:"project_id"`
	IngressAddr    string       `json:"ingress_addr"`
	HostID         string       `json:"host_id"`
	HostName       string       `json:"host_name,omitempty"`
	Alias          string       `json:"alias,omitempty"`
	User           string       `json:"user,omitempty"`
	RemoteAddr     string       `json:"remote_addr,omitempty"`
	RemoteInfo     *ipinfo.Info `json:"remote_info,omitempty"`
	Version        string       `json:"version,omitempty"`
	GroupDispatch  bool         `json:"group_dispatch"`
	ConnectedAt    time.Time    `json:"connected_at"`
	DisconnectedAt *time.Time   `json:"disconnected_at,omitempty"`
}

// NewSessionView is s as API clients see it.
func NewSessionView(s *storage.Session) SessionView {
	resp := SessionView{
		ID: s.ID, ProjectID: s.ProjectID, IngressAddr: s.IngressAddr, HostID: s.HostID,
		Alias: s.Alias, User: s.User, RemoteAddr: s.RemoteAddr, Version: s.Version,
		GroupDispatch: s.GroupDispatch,
		ConnectedAt:   s.ConnectedAt, DisconnectedAt: s.DisconnectedAt,
	}
	if s.RemoteAddr != "" {
		info := ipinfo.Lookup(s.RemoteAddr)
		resp.RemoteInfo = &info
	}
	return resp
}
