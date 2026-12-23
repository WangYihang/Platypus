// Close reasons of the terminal WebSocket (#438). A server that drains
// for an upgrade or restart closes open terminals with code 1012 and
// this reason once its grace period ends, or when the agent's link
// moves to another server replica. The shell is gone; reopening the
// terminal reaches the agent wherever it reconnected.
export const CONNECTION_MOVED = "connection_moved";

// A shell the agent could not start (#500): an explicitly chosen shell
// the host lacks, or one its allowlist refuses. The agent's error
// follows the prefix. A named shell has no fallback.
export const SHELL_FAILED = "shell_failed: ";

// The host's agent connected again while the terminal ran on its earlier
// link, or that link just ended. Both take the shell with them.
export const AGENT_RECONNECTED = "agent_reconnected";
export const LINK_LOST = "link_lost";

// The user signed out, or may no longer open a shell on the host.
export const ACCESS_ENDED = "access_ended";

// shellFailure returns the agent's error when the terminal closed
// because its shell could not start, else null.
export function shellFailure(reason?: string): string | null {
    const i = reason ? reason.indexOf(SHELL_FAILED) : -1;
    return reason && i >= 0 ? reason.slice(i + SHELL_FAILED.length) : null;
}

// terminalClosedMessage is the line the terminal prints when its
// connection closes. The browser passes the bare close reason; the
// desktop app passes the Go client's error text, which quotes it.
export function terminalClosedMessage(reason?: string): string {
    if (reason?.includes(CONNECTION_MOVED)) {
        return "\r\n[connection moved: the server is restarting for an upgrade. Reopen the terminal to continue.]\r\n";
    }
    const failed = shellFailure(reason);
    if (failed !== null) {
        return `\r\n[the shell could not start: ${failed}]\r\n`;
    }
    if (reason?.includes(AGENT_RECONNECTED)) {
        return "\r\n[the host's agent connected again, which ended this terminal]\r\n";
    }
    if (reason?.includes(LINK_LOST)) {
        return "\r\n[the connection to the host was lost]\r\n";
    }
    if (reason?.includes(ACCESS_ENDED)) {
        return "\r\n[your access to this host's terminal ended]\r\n";
    }
    return "\r\n[connection closed]\r\n";
}
