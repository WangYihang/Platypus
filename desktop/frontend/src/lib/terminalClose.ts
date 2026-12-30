// Close reasons of the terminal WebSocket (#438). A server that stops
// closes open terminals with code 1012 and this reason at once, also
// those of agents linked to it that another replica shows. The shell is
// gone; a new terminal reaches the agent wherever it reconnected.
import { t } from "@/i18n";

import { lookOnlyRefusal } from "./lookOnly";

export const CONNECTION_MOVED = "connection_moved";

// Of this page, not of the server: the connection broke, and when it was there
// again the shell was gone.
export const CONNECTION_LOST = "connection_lost";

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

// Nobody had the terminal open for a day (KeptUnattended in
// internal/operations/kept_terminals.go).
export const UNATTENDED = "unattended";

// The project was deleted, and the host with it. The desktop app quotes the
// reason; ACCESS_ENDED has this word in it as well.
export const projectDeleted = (reason?: string) => /^ended$|"ended"/.test(reason ?? "");

// Why a container took no terminal, in the words of the server
// (internal/operations/container_terminal.go).
const CONTAINER_REFUSALS = {
    "the container has no shell": "noShell",
    "the container does not have this shell": "notThisShell",
    "the container is stopped or paused": "notRunning",
    "the container is gone": "gone",
    "the container did not answer in time": "noAnswer",
} as const;

// shellFailure returns why the terminal closed when its shell could
// not start, usually the agent's error, else null.
export function shellFailure(reason?: string): string | null {
    const i = reason ? reason.indexOf(SHELL_FAILED) : -1;
    if (!reason || i < 0) return null;
    const why = reason.slice(i + SHELL_FAILED.length);
    for (const [text, key] of Object.entries(CONTAINER_REFUSALS)) {
        if (why.startsWith(text)) return t(`common:containerShell.${key}`);
    }
    return why;
}

/** Who ended the terminal, if somebody else did. */
export const endedBy = (reason?: string): string | undefined => /^ended_by:(.*)$/s.exec(reason ?? "")?.[1];

const line = (text: string) => `\r\n[${text}]\r\n`;

// terminalClosedMessage is the line the terminal prints when its
// connection closes. The browser passes the bare close reason; the
// desktop app passes the Go client's error text, which quotes it.
export function terminalClosedMessage(reason?: string): string {
    // First: a name can have any of the words below in it.
    const name = endedBy(reason);
    if (name !== undefined) return line(t("common:terminalClosed.endedBy", { name }));
    if (reason?.includes(CONNECTION_MOVED)) {
        return line(t("common:terminalClosed.moved"));
    }
    if (reason === CONNECTION_LOST) {
        return line(t("common:terminalClosed.lost"));
    }
    const refused = lookOnlyRefusal(reason);
    if (refused) return line(refused);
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
    if (reason === UNATTENDED) return line(t("common:terminalClosed.unattended"));
    if (projectDeleted(reason)) {
        return line(t("common:terminalClosed.projectDeleted"));
    }
    if (reason?.includes(ACCESS_ENDED)) {
        return line(t("common:terminalClosed.accessEnded"));
    }
    return line(t("common:terminalClosed.closed"));
}
