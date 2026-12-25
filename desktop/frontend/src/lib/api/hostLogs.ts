import { authJSON } from "../auth";
import type * as api from "./schema.gen";

/** Project-level forwarding level the server pushes to agents (#418). */
export type LogForwardLevel = api.HostLogForwarding["level"];

export const LOG_FORWARD_LEVELS: readonly LogForwardLevel[] = [
    "off",
    "error",
    "warn",
    "info",
    "debug",
];

/** One forwarded line from the server's in-memory window for a host. */
export type HostLogEntry = api.Entry;

export type HostLogForwarding = api.HostLogForwarding;

export type HostLogs = api.HostLogsResponse;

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
    return { ...r, entries: r.entries ?? [], counts: r.counts ?? {} };
}
