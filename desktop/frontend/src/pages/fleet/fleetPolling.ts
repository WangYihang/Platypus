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

// useLiveHosts reads all that tells whether a project's hosts are online
// again when the server says that one changed. The shell calls it, once
// for every page.
export function useLiveHosts(projectID: string | undefined): void {
    const queryClient = useQueryClient();
    useEffect(
        () =>
            onNotify(NotifyEvent.HostsChanged, (data) => {
                const id = (data as HostsChangedPayload | null)?.project_id;
                if (!id || id !== projectID) return;
                for (const queryKey of [
                    qk.hosts(id),
                    qk.pendingHosts(id),
                    qk.hostsOf(id),
                    qk.hostSessionsOf(id),
                    qk.sessionStats(id),
                    qk.agentUpgradeSummary(id),
                    qk.topology(id),
                ]) {
                    void queryClient.invalidateQueries({ queryKey });
                }
            }),
        [projectID, queryClient],
    );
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
