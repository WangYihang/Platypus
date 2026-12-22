import { useEffect, useState } from "react";
import type { QueryClient } from "@tanstack/react-query";

import { qk } from "../../lib/queryKeys";
import { useLiveQueries } from "../../lib/queries/live";
import { getActiveServerId } from "../../lib/servers";
import {
    NotifyEvent,
    connectionState,
    onConnectionStateChange,
} from "../../lib/notify";

// How often the host list polls (#435). Changes are pushed over /notify
// when it is connected, so polling is then only a safety net; each poll
// of an unchanged list is a bodiless 304.
export const FLEET_POLL_PUSHED_MS = 30_000;
export const FLEET_POLL_UNPUSHED_MS = 15_000;

const reloadHosts = (client: QueryClient, projectID: string) =>
    Promise.all(
        [
            qk.hosts(projectID),
            qk.pendingHosts(projectID),
            qk.hostsOf(projectID),
            qk.hostSessionsOf(projectID),
            qk.sessionStats(projectID),
            qk.agentUpgradeSummary(projectID),
            qk.topology(projectID),
        ].map((queryKey) => client.invalidateQueries({ queryKey })),
    );

// useLiveHosts reads all that tells whether a project's hosts are online
// again when the server says that one changed. The shell calls it, once
// for every page.
export function useLiveHosts(projectID: string | undefined): void {
    useLiveQueries(NotifyEvent.HostsChanged, projectID, reloadHosts);
}

// useFleetPollMs is the interval to poll host lists at: longer while the
// active server's /notify socket is connected, so pushes can arrive.
export function useFleetPollMs(): number {
    const [connected, setConnected] = useState(
        () => connectionState(getActiveServerId() ?? "") === "connected",
    );
    useEffect(
        () =>
            onConnectionStateChange((serverId, state) => {
                if (serverId === getActiveServerId()) setConnected(state === "connected");
            }),
        [],
    );
    return connected ? FLEET_POLL_PUSHED_MS : FLEET_POLL_UNPUSHED_MS;
}
