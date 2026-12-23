// Package hostservices holds the services and timers of a host as the server
// keeps them (#583), and says which have failed or keep restarting. Collecting
// is internal/inventory's job.
package hostservices

// Page is one page of what sys-systemd-linux answers to collect_services, by
// name. It reports, the server judges.
type Page struct {
	// Manager is systemd or openrc, or empty: then Unavailable says why.
	Manager     string  `json:"manager"`
	Unavailable string  `json:"unavailable"`
	Items       []State `json:"items"`
	NextCursor  string  `json:"next_cursor"`
	Done        bool    `json:"done"`
}

// State is what the host says about a service or timer. What is empty, 0 or nil
// is unknown or does not apply; OpenRC gives only Name, Active and Restarts.
type State struct {
	Name   string `json:"name"`
	Load   string `json:"load,omitempty" jsonschema:"Such as loaded, masked or not-found. Missing where OpenRC runs the services."`
	Active string `json:"active" jsonschema:"With systemd: active, inactive, failed, activating or deactivating. With OpenRC: started, stopped, crashed and others."`
	Sub    string `json:"sub,omitempty"`
	Result string `json:"result,omitempty" jsonschema:"How the last run ended in the words of systemd: success, exit-code, signal, core-dump, timeout, oom-kill, watchdog, start-limit-hit, resources or protocol."`
	// Restarts counts the automatic ones. A manual start sets it to 0.
	Restarts *int64 `json:"restarts,omitempty" jsonschema:"Automatic restarts since it was last started by hand."`
	// How the main process ended the last time, and when.
	ExitCode      *int  `json:"exit_code,omitempty"`
	Signal        *int  `json:"signal,omitempty"`
	ExitedAtUnix  int64 `json:"exited_at_unix,omitempty" jsonschema:"When the main process last ended."`
	ChangedAtUnix int64 `json:"changed_at_unix,omitempty" jsonschema:"Since when it is in this state."`
	// Triggers is what a timer starts: the result of the job is there.
	Triggers        string `json:"triggers,omitempty" jsonschema:"For a timer: what it starts."`
	TriggeredAtUnix int64  `json:"triggered_at_unix,omitempty"`
}

// LastGoodRun is when the last run of a service ended, if it ended with exit
// code 0, or 0. systemd forgets it when the host restarts, when the next run
// starts, and at once for a service that no timer or target refers to. So
// Service keeps the last one.
func (s *State) LastGoodRun() int64 {
	// Before that, ExecStartPost or ExecStopPost may still fail.
	ended := s.Active == "inactive" || s.Active == "active"
	// "systemctl reset-failed" makes the result of a failed run a success.
	if !ended || s.Result != "success" || s.ExitCode == nil || *s.ExitCode != 0 {
		return 0
	}
	return s.ExitedAtUnix
}
