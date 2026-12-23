// Close reasons of the terminal WebSocket (#438). A server that drains
// for an upgrade or restart closes open terminals with code 1012 and
// this reason once its grace period ends, or when the agent's link
// moves to another server replica. The shell is gone; reopening the
// terminal reaches the agent wherever it reconnected.
import { t } from "@/i18n";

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

// The project was deleted, and the host with it. The desktop app quotes the
// reason; ACCESS_ENDED has this word in it as well.
export const projectDeleted = (reason?: string) => /^ended$|"ended"/.test(reason ?? "");

// shellFailure returns the agent's error when the terminal closed
// because its shell could not start, else null.
export function shellFailure(reason?: string): string | null {
    const i = reason ? reason.indexOf(SHELL_FAILED) : -1;
    return reason && i >= 0 ? reason.slice(i + SHELL_FAILED.length) : null;
}

const line = (text: string) => `\r\n[${text}]\r\n`;

// terminalClosedMessage is the line the terminal prints when its
// connection closes. The browser passes the bare close reason; the
// desktop app passes the Go client's error text, which quotes it.
export function terminalClosedMessage(reason?: string): string {
    if (reason?.includes(CONNECTION_MOVED)) {
        return line(t("common:terminalClosed.moved"));
    }
    const failed = shellFailure(reason);
    if (failed !== null) {
        return line(t("common:terminalClosed.shellFailed", { error: failed }));
    }
    if (reason?.includes(AGENT_RECONNECTED)) {
        return line(t("common:terminalClosed.reconnected"));
    }
    if (reason?.includes(LINK_LOST)) {
        return line(t("common:terminalClosed.linkLost"));
    }
    if (projectDeleted(reason)) {
        return line(t("common:terminalClosed.projectDeleted"));
    }
    if (reason?.includes(ACCESS_ENDED)) {
        return line(t("common:terminalClosed.accessEnded"));
    }
    return line(t("common:terminalClosed.closed"));
}
