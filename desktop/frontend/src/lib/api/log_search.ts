import { WAIT } from "../answer";
import { ApiError } from "../apiError";
import { authFetch } from "../auth";
import { readLines } from "./ndjson";
import type * as api from "./schema.gen";

// A search in the logs of many hosts (#652), as in
// internal/operations/ops_log_search.go.

export type LogSearch = Omit<api.LogSearchBody, "source"> & { source: "journal" | "file" | "container" };

export type LogSearchHost = api.LogSearchHost;

export type LogEntry = api.LogEntry;

export const MAX_LOG_SEARCH_HOSTS = 100;

/** Searches now; onHost gets each host as it is done. Aborting the signal
 *  ends the search on the hosts too. */
export async function searchLogs(
    pid: string,
    search: LogSearch,
    { signal, onHost }: { signal: AbortSignal; onHost: (host: LogSearchHost) => void },
): Promise<api.LogSearchEnd> {
    const response = await authFetch(`/api/v1/projects/${encodeURIComponent(pid)}/logs/search`, {
        method: "POST",
        waitMs: WAIT.none,
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(search),
        signal,
    });
    let end: api.LogSearchEnd | undefined;
    await readLines(response, (line) => {
        const got = JSON.parse(line) as api.LogSearchEvent & { error?: string };
        if (got.error) throw new ApiError(502, line);
        if (got.host) onHost(got.host);
        end = got.result;
        return !!end;
    });
    // i18n-ignore: what a browser says when the connection breaks
    if (!end) throw new TypeError("Failed to fetch");
    return end;
}
