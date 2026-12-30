import { useCallback, useEffect, useRef, useState } from "react";

import { type Host, type LogSearch, type LogSearchHost, searchLogs } from "@/lib/api";

export interface Search {
    asked: Omit<LogSearch, "agent_ids">;
    hosts: readonly Host[];
    /** How many hosts were left out as they are look-only: a search runs a command. */
    lookOnly: number;
    /** What came, by agent. */
    found: ReadonlyMap<string, LogSearchHost>;
    state: "running" | "done" | "stopped" | "failed";
    error?: unknown;
    /** How many secrets were masked, known at the end. */
    masked: number;
}

// useLogSearch runs one search at a time. Leaving the page ends it, on the
// hosts too.
export function useLogSearch(projectID: string) {
    const [search, setSearch] = useState<Search>();
    const running = useRef<AbortController>(undefined);
    useEffect(() => () => running.current?.abort(), []);

    const start = useCallback(
        async (asked: Search["asked"], hosts: readonly Host[], lookOnly: number) => {
            running.current?.abort();
            const abort = (running.current = new AbortController());
            const found = new Map<string, LogSearchHost>();
            const now = (rest: Pick<Search, "state"> & Partial<Search>) => {
                if (running.current === abort) setSearch({ asked, hosts, lookOnly, found: new Map(found), masked: 0, ...rest });
            };
            now({ state: "running" });
            try {
                const end = await searchLogs(projectID, { ...asked, agent_ids: hosts.map((h) => h.agent_id!) }, {
                    signal: abort.signal,
                    onHost: (h) => {
                        found.set(h.agent_id, h);
                        now({ state: "running" });
                    },
                });
                now({ state: "done", masked: end.masked_values });
            } catch (error) {
                now(abort.signal.aborted ? { state: "stopped" } : { state: "failed", error });
            }
        },
        [projectID],
    );
    const stop = useCallback(() => running.current?.abort(), []);
    return { search, start, stop };
}
