import { useEffect, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { qk } from "../../lib/queryKeys";
import { getActiveServerId } from "../../lib/servers";
import {
    type HostsChangedPayload,
    NotifyEvent,
    connectionState,
    onConnectionStateChange,
    onNotify,
} from "../../lib/notify";

// How often the host list polls (#435). Changes are pushed over /notify
// when it is connected, so polling is then only a safety net; each poll
// of an unchanged list is a bodiless 304.
export const FLEET_POLL_PUSHED_MS = 30_000;
export const FLEET_POLL_UNPUSHED_MS = 15_000;

// useLiveHosts reloads the project's host lists whenever the server
// pushes a change, and returns the interval to poll them at: longer
// while the active server's /notify socket is connected, so pushes can
// arrive at all.
export function useLiveHosts(projectID: string): number {
    const queryClient = useQueryClient();
    const [connected, setConnected] = useState(
        () => connectionState(getActiveServerId() ?? "") === "connected",
    );
    useEffect(() => {
        const unsubState = onConnectionStateChange((serverId, state) => {
            if (serverId === getActiveServerId()) setConnected(state === "connected");
        });
        const unsubEvent = onNotify(NotifyEvent.HostsChanged, (data) => {
            if ((data as HostsChangedPayload | null)?.project_id !== projectID) return;
            void queryClient.invalidateQueries({ queryKey: qk.hosts(projectID) });
            void queryClient.invalidateQueries({ queryKey: qk.pendingHosts(projectID) });
        });
        return () => {
            unsubState();
            unsubEvent();
        };
    }, [projectID, queryClient]);
    return connected ? FLEET_POLL_PUSHED_MS : FLEET_POLL_UNPUSHED_MS;
}
