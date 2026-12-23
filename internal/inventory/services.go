package inventory

// Failed and looping services (#583): what sys-systemd-linux 1.1.0 answers to
// collect_services, a page at a time. It reports, the server judges.

// ServicesPluginID is the plugin that collects them, on Linux only.
const ServicesPluginID = "com.platypus.sys-systemd-linux"

// ServicePage is one page of collect_services, by name.
type ServicePage struct {
	// Manager is systemd or openrc, or empty: then Unavailable says why.
	Manager     string         `json:"manager"`
	Unavailable string         `json:"unavailable"`
	Items       []ServiceState `json:"items"`
	NextCursor  string         `json:"next_cursor"`
	Done        bool           `json:"done"`
}

// ServiceState is a service or timer. What is empty, 0 or nil is unknown or
// does not apply; OpenRC gives only Name, Active and Restarts.
type ServiceState struct {
	Name   string `json:"name"`
	Load   string `json:"load,omitempty"`
	Active string `json:"active"`
	Sub    string `json:"sub,omitempty"`
	Result string `json:"result,omitempty"`
	// Restarts counts the automatic ones. A manual start sets it to 0.
	Restarts *int64 `json:"restarts,omitempty"`
	// How the main process ended the last time, and when.
	ExitCode      *int  `json:"exit_code,omitempty"`
	Signal        *int  `json:"signal,omitempty"`
	ExitedAtUnix  int64 `json:"exited_at_unix,omitempty"`
	ChangedAtUnix int64 `json:"changed_at_unix,omitempty"`
	// Triggers is what a timer starts: the result of the job is there.
	Triggers        string `json:"triggers,omitempty"`
	TriggeredAtUnix int64  `json:"triggered_at_unix,omitempty"`
}

// LastGoodRun is when the last run of a service ended, if it ended with exit
// code 0, or 0. systemd forgets it when the host restarts, when the next run
// starts, and at once for a service that no timer or target refers to. So
// whoever needs it keeps the last one.
func (s *ServiceState) LastGoodRun() int64 {
	// Before that, ExecStartPost or ExecStopPost may still fail.
	ended := s.Active == "inactive" || s.Active == "active"
	// "systemctl reset-failed" makes the result of a failed run a success.
	if !ended || s.Result != "success" || s.ExitCode == nil || *s.ExitCode != 0 {
		return 0
	}
	return s.ExitedAtUnix
}
