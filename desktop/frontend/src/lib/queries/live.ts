import { useEffect } from "react";
import { type QueryClient, useQueryClient } from "@tanstack/react-query";

import { type ProjectPayload, connectionState, onConnectionStateChange, onNotify } from "@/lib/notify";
import { getActiveServerId } from "@/lib/servers";

/**
 * useLiveQueries reads things of a project again each time the server says
 * by event that they changed, and when the connection for events is back:
 * nothing said what changed without it. reload does it and must be a constant.
 */
export function useLiveQueries(
    event: string,
    projectID: string | undefined,
    reload: (client: QueryClient, projectID: string) => Promise<unknown>,
): void {
    const client = useQueryClient();
    useEffect(() => {
        if (!projectID) return;
        const rounds = oneAtATime(() => reload(client, projectID));
        const off = onNotify(event, (data) => {
            if ((data as ProjectPayload | null)?.project_id === projectID) rounds.ask();
        });
        let was = connectionState(getActiveServerId() ?? "") === "connected";
        let missed = false;
        const offState = onConnectionStateChange((server, state) => {
            if (server !== getActiveServerId()) return;
            if (state !== "connected") missed = was;
            else {
                was = true;
                if (missed) rounds.ask();
                missed = false;
            }
        });
        return () => {
            off();
            offState();
            rounds.end();
        };
    }, [client, event, projectID, reload]);
}

// oneAtATime runs round when asked. Asked during a round, it runs one more
// once that is over, however often it was asked: a slow server is never
// asked for the same thing twice at once. In a hidden tab the round waits
// until the tab shows.
function oneAtATime(round: () => Promise<unknown>) {
    let running = false;
    let due = false;
    let ended = false;
    const run = async () => {
        if (running) return;
        running = true;
        while (due && !ended && !document.hidden) {
            due = false;
            // Each query keeps its own error.
            await round().catch(() => undefined);
        }
        running = false;
    };
    const onShow = () => void run();
    document.addEventListener("visibilitychange", onShow);
    return {
        ask: () => {
            due = true;
            void run();
        },
        end: () => {
            ended = true;
            document.removeEventListener("visibilitychange", onShow);
        },
    };
}
