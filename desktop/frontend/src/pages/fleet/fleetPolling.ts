import { useEffect, useState } from "react";

import type { Host, InstallArtifactListItem } from "../../lib/api";
import { getActiveServerId } from "../../lib/servers";
import {
    type HostsChangedPayload,
    NotifyEvent,
    connectionState,
    onConnectionStateChange,
    onNotify,
} from "../../lib/notify";

// How often the Fleet cards poll hosts and install artifacts (#435).
// While an enrollment or approval is pending the card moves through
// states within seconds, so poll fast. Otherwise poll slowly: changes
// are pushed over /notify when it is connected, and each poll of an
// unchanged host list is a bodiless 304.
export const FLEET_POLL_PENDING_MS = 4_000;
export const FLEET_POLL_PUSHED_MS = 30_000;
export const FLEET_POLL_UNPUSHED_MS = 15_000;

export function fleetPollInterval({ pending, pushed }: { pending: boolean; pushed: boolean }): number {
    if (pending) return FLEET_POLL_PENDING_MS;
    return pushed ? FLEET_POLL_PUSHED_MS : FLEET_POLL_UNPUSHED_MS;
}

// fleetHasPending: an install command is waiting for its agent to dial
// in, or a host is waiting for approval.
export function fleetHasPending(
    hosts: Pick<Host, "approval_status">[] | undefined,
    artifacts: Pick<InstallArtifactListItem, "status" | "consumed_at">[] | undefined,
): boolean {
    return (
        (artifacts ?? []).some((a) => a.status === "pending" && !a.consumed_at) ||
        (hosts ?? []).some((h) => h.approval_status === "pending")
    );
}

// useHostsPush calls onChange whenever the server pushes a host-list
// change for projectID, and returns whether the active server's
// /notify socket is connected (so pushes can arrive at all).
export function useHostsPush(projectID: string, onChange: () => void): boolean {
    const [connected, setConnected] = useState(
        () => connectionState(getActiveServerId() ?? "") === "connected",
    );
    useEffect(() => {
        const unsubState = onConnectionStateChange((serverId, state) => {
            if (serverId === getActiveServerId()) setConnected(state === "connected");
        });
        const unsubEvent = onNotify(NotifyEvent.HostsChanged, (data) => {
            if ((data as HostsChangedPayload | null)?.project_id === projectID) onChange();
        });
        return () => {
            unsubState();
            unsubEvent();
        };
    }, [projectID, onChange]);
    return connected;
}
