import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";

import { type ContainerLogs, getContainerLogs } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

/** How often a live log asks for new lines. */
export const LIVE_MS = 2_000;
/** How many new lines it asks for: --tail keeps the host from reading the whole log. */
export const LIVE_LINES = 1_000;
/** How many lines the browser keeps, and the most the server gives. */
export const MAX_LINES = 5_000;

type Line = ContainerLogs["lines"][number];

/** no: a number that stays with the line while others come and go. */
export type LogLine = Line & { no: number };

export interface Log {
    lines: LogLine[];
    tooLarge: boolean;
    incomplete: boolean;
    /** Lines between two answers are missing. */
    skipped: boolean;
}

// addTo puts an answer to the end of a log. The answer begins with the time
// of the log's last line, as others can have the same, so those are replaced.
export function addTo(before: Log | undefined, answer: ContainerLogs): Log {
    const { incomplete } = answer;
    if (!before) return { lines: numbered(answer.lines, 0), tooLarge: answer.too_large, incomplete, skipped: false };
    // No lines: the log was emptied since. What was read stays.
    if (!answer.lines.length) return { ...before, incomplete };
    const last = before.lines.at(-1);
    const kept = before.lines.filter((l) => l.time !== last?.time);
    const from = kept.length ? kept.at(-1)!.no + 1 : (before.lines[0]?.no ?? 0);
    const gap = !!last && answer.lines[0]!.time !== last.time;
    return {
        lines: [...kept, ...numbered(answer.lines, from)].slice(-MAX_LINES),
        tooLarge: before.tooLarge,
        incomplete,
        skipped: before.skipped || (gap && (answer.too_large || answer.lines.length >= LIVE_LINES)),
    };
}

const numbered = (lines: Line[], from: number): LogLine[] => lines.map((l, i) => ({ ...l, no: from + i }));

// useContainerLog reads the last lines, and while live the new ones after
// them. The same request again and again rather than one that stays open: a
// quiet container's would stay on the host after the browser is gone.
export function useContainerLog(projectID: string, hostID: string, id: string, lines: number, live: boolean) {
    const queryClient = useQueryClient();
    const queryKey = qk.containerLogs(projectID, hostID, id, lines);
    return useQuery({
        queryKey,
        queryFn: async () => {
            const before = queryClient.getQueryData<Log>(queryKey);
            const since = before?.lines.at(-1)?.time;
            const answer = await getContainerLogs(projectID, hostID, id, since ? LIVE_LINES : lines, since);
            return addTo(before, answer);
        },
        refetchInterval: live && LIVE_MS,
        refetchOnWindowFocus: live,
        placeholderData: keepPreviousData,
        structuralSharing: false,
        // The next reading begins anew.
        gcTime: 0,
        retry: false,
    });
}
