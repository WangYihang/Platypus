import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import type { Host, Preparation } from "@/lib/api";

export type Phase = "running" | "ready" | "failed";

// A host that is ready within a second is not announced.
const QUIET_MS = 1000;
const READY_MS = 5000;

/** What the bar shows: nothing in the first second, and at the end for a
 *  moment that the host is ready, if it was seen running. */
export function usePhase(p: Preparation | undefined): Phase | undefined {
    const round = p?.round?.id;
    const state = p?.state;
    const quiet = Math.max(QUIET_MS - (p?.round?.elapsed_ms ?? 0), 0);
    const [seen, setSeen] = useState<string>();
    const wait = seen === round ? (state === "done" ? READY_MS : undefined) : state === "running" ? quiet : undefined;
    useEffect(() => {
        if (wait === undefined) return;
        const timer = setTimeout(() => setSeen(state === "done" ? undefined : round), wait);
        return () => clearTimeout(timer);
    }, [wait, state, round]);
    if (state === "failed") return "failed";
    if (!round || seen !== round) return undefined;
    if (state === "running") return "running";
    return state === "done" ? "ready" : undefined;
}

/** Reads what failed on the page of a host again whenever more of it works,
 *  and its plugins once all are there. */
export function useGoOn(p: Preparation, { project_id, id, agent_id = "" }: Pick<Host, "project_id" | "id" | "agent_id">) {
    const client = useQueryClient();
    const over = p.state !== "running";
    const works = `${over} ${p.milestones.filter((m) => m.done === m.total).length}`;
    const before = useRef(works);
    useEffect(() => {
        if (works === before.current) return;
        before.current = works;
        void client.invalidateQueries({
            predicate: ({ queryKey, state }) => state.status === "error" && queryKey.some((k) => k === id || k === agent_id),
        });
        if (over) void client.invalidateQueries({ queryKey: ["agent-plugins", project_id, agent_id] });
    }, [client, project_id, id, agent_id, works, over]);
}
