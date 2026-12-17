// Close reasons of the terminal WebSocket (#438). A server that drains
// for an upgrade or restart closes open terminals with code 1012 and
// this reason once its grace period ends, or when the agent's link
// moves to another server replica. The shell is gone; reopening the
// terminal reaches the agent wherever it reconnected.
export const CONNECTION_MOVED = "connection_moved";

// terminalClosedMessage is the line the terminal prints when its
// connection closes. The browser passes the bare close reason; the
// desktop app passes the Go client's error text, which quotes it.
export function terminalClosedMessage(reason?: string): string {
    if (reason?.includes(CONNECTION_MOVED)) {
        return "\r\n[connection moved: the server is restarting for an upgrade. Reopen the terminal to continue.]\r\n";
    }
    return "\r\n[connection closed]\r\n";
}
