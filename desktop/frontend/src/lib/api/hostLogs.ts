import { authJSON } from "../auth";

/** Project-level forwarding level the server pushes to agents (#418). */
export type LogForwardLevel = "off" | "error" | "warn" | "info" | "debug";

export const LOG_FORWARD_LEVELS: readonly LogForwardLevel[] = [
    "off",
    "error",
    "warn",
    "info",
    "debug",
];

/** One forwarded line from the server's in-memory window for a host. */
export interface HostLogEntry {
    time: string;
    level: string;
    /** "agent" for the agent's own log, "plugin" for a plugin's. */
    source: string;
    plugin?: string;
    message: string;
    attrs?: Record<string, string>;
}

export interface HostLogForwarding {
    /** False when the host's agent does not advertise log forwarding. */
    supported: boolean;
    /** True while the agent's log stream is open. */
    streaming: boolean;
    level: LogForwardLevel;
}

export interface HostLogs {
    entries: HostLogEntry[];
    forwarding: HostLogForwarding;
}

export interface HostLogsQuery {
    limit?: number;
    plugin?: string;
    source?: "agent" | "plugin";
}

/**
 * Recent forwarded log lines for one host, oldest first. Served from
 * the server's bounded window; the agent is not asked.
 */
export async function hostLogs(
    pid: string,
    hid: string,
    q: HostLogsQuery = {},
): Promise<HostLogs> {
    const params = new URLSearchParams();
    if (q.limit) params.set("limit", String(q.limit));
    if (q.plugin) params.set("plugin", q.plugin);
    if (q.source) params.set("source", q.source);
    const qs = params.toString();
    const r = await authJSON<HostLogs>(
        `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/logs` +
            (qs ? `?${qs}` : ""),
    );
    return { entries: r.entries ?? [], forwarding: r.forwarding };
}
