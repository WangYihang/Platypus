package cli

import (
	"fmt"
	"strings"
)

// The close codes of a terminal and a tunnel (handler_terminal_v2.go in
// internal/api, and drain.CloseCode).
const (
	endMoved       = 1012 // the server stops or starts again
	endReconnected = 4002
	endLinkLost    = 4003
	endAccess      = 4004
	endTaken       = 4005
)

// ends says what the reasons of the server mean (operations.Tunnel…,
// drain.CloseReason).
var ends = map[string]string{
	"access_ended":      "you may not use it any more: you signed out, the access token was revoked or has expired, or your role changed",
	"ended":             "it was ended in Platypus, or your account, the project or the host was deleted",
	"turned_off":        "port forwarding was turned off, on the server or in the project",
	"too_many_tunnels":  "fewer tunnels are allowed now than were open",
	"idle":              "it had no connection for too long",
	"time_limit":        "it reached the longest time that the server allows",
	"streams_left_open": "too many of its connections were not closed",
	"link_lost":         "the host is not connected to the server any more",
	"agent_reconnected": "the host connected to the server again",
	"connection_moved":  "the server is stopping or starting again",
}

func endText(code int, reason string) string {
	if why, ok := ends[reason]; ok {
		return why
	}
	if why, ok := strings.CutPrefix(reason, "shell_failed: "); ok {
		return "the shell could not start: " + why
	}
	return fmt.Sprintf("%s (close code %d)", reason, code)
}

// terminalExit is the exit code for the end of a terminal, and its code for
// programs.
func terminalExit(code int) (exit int, name string) {
	switch code {
	case endAccess:
		return exitRefused, "forbidden"
	case endTaken:
		return exitTaken, "taken"
	case endReconnected, endLinkLost:
		return exitNotAll, "offline"
	case endMoved:
		return exitUnreachable, "unreachable"
	}
	return exitFailed, "failed"
}
