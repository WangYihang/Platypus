// useTopology — the page-level controller hook.
//
// Responsibilities:
//   1. Fetch the initial TopologySnapshot from the REST API.
//   2. Subscribe to /notify and reduce topology.* events into the
//      same shape.
//   3. For link_stats events, compute per-edge instantaneous rate by
//      diffing against the previous observation (wrap-tolerant).

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { qk } from "../../lib/queryKeys";

import {
    TopologySnapshot,
    TopologyMachine,
    TopologyMeshNodeRef,
    TopologyLink,
    fetchTopologySnapshot,
} from "../../lib/api";
import {
    NotifyEvent,
    onNotify,
    TopologyLinkStatsPayload,
    TopologyLinkUpPayload,
    TopologyLinkDownPayload,
} from "../../lib/notify";

export interface TopologyState {
    snapshot: TopologySnapshot | null;
    // Derived, per-edge rates: bytes/s and msgs/s, keyed by canonical
    // "a|b" pair. Computed from successive link_stats frames.
    linkRates: Map<string, LinkRate>;
    loading: boolean;
    error: unknown;
    refetch: () => unknown;
}

export interface LinkRate {
    bytesInPerSec: number;
    bytesOutPerSec: number;
    msgsInPerSec: number;
    msgsOutPerSec: number;
    rttMs: number;
    at: number; // unix ms of the most recent observation
}

function edgeKey(a: string, b: string): string {
    return a < b ? `${a}|${b}` : `${b}|${a}`;
}

export function useTopology(projectId: string): TopologyState {
    const queryClient = useQueryClient();

    // The snapshot is fetched once and then patched by topology.*
    // events. Both used to write a local useState, which meant the
    // fetch was a hand-rolled effect — cancelled flag, loading and
    // error mirrored by hand — sitting next to the patchers.
    //
    // The query owns it now and the patchers write through
    // setQueryData. Their updater bodies are unchanged; only what
    // they update moved. One store instead of a fetch feeding a state
    // that then diverges from it.
    const snapshotKey = useMemo(() => qk.topology(projectId), [projectId]);
    const snapshotQuery = useQuery({
        queryKey: snapshotKey,
        queryFn: () => fetchTopologySnapshot(projectId),
        refetchOnWindowFocus: false,
    });
    const snapshot = snapshotQuery.data ?? null;
    const loading = snapshotQuery.isPending;
    const { error, refetch } = snapshotQuery;

    // Same signature as the old setSnapshot, so the patchers below did
    // not have to change shape.
    const setSnapshot = useCallback(
        (updater: (prev: TopologySnapshot | null) => TopologySnapshot | null) => {
            queryClient.setQueryData<TopologySnapshot | null>(snapshotKey, (prev) =>
                updater(prev ?? null),
            );
        },
        [queryClient, snapshotKey],
    );
    const [linkRates, setLinkRates] = useState<Map<string, LinkRate>>(() => new Map());

    // Per-edge last cumulative observation. Ref so updating doesn't
    // trigger a rerender — we only push the derived rate to state.
    const prevLinkSamples = useRef<
        Map<string, { bytesIn: number; bytesOut: number; msgsIn: number; msgsOut: number; at: number }>
    >(new Map());

    // Subscribe to topology.* notify events.
    useEffect(() => {
        const unsubs: Array<() => void> = [];

        unsubs.push(
            onNotify(NotifyEvent.TopologyLinkStats, (data) => {
                const payload = data as TopologyLinkStatsPayload;
                if (payload.project_id !== projectId) return;
                const now = Date.now();
                setLinkRates((prev) => {
                    const next = new Map(prev);
                    for (const l of payload.links) {
                        const key = edgeKey(l.a, l.b);
                        const before = prevLinkSamples.current.get(key);
                        prevLinkSamples.current.set(key, {
                            bytesIn: l.bytes_in,
                            bytesOut: l.bytes_out,
                            msgsIn: l.msgs_in,
                            msgsOut: l.msgs_out,
                            at: now,
                        });
                        if (!before) {
                            next.set(key, {
                                bytesInPerSec: 0,
                                bytesOutPerSec: 0,
                                msgsInPerSec: 0,
                                msgsOutPerSec: 0,
                                rttMs: l.rtt_ns / 1e6,
                                at: now,
                            });
                            continue;
                        }
                        const dt = Math.max(1, (now - before.at) / 1000);
                        // Wrap-tolerant: a decrease resets the baseline to the
                        // current sample. Avoids wildly negative rates on
                        // agent restart.
                        const delta = (cur: number, prev: number) =>
                            cur >= prev ? (cur - prev) / dt : 0;
                        next.set(key, {
                            bytesInPerSec: delta(l.bytes_in, before.bytesIn),
                            bytesOutPerSec: delta(l.bytes_out, before.bytesOut),
                            msgsInPerSec: delta(l.msgs_in, before.msgsIn),
                            msgsOutPerSec: delta(l.msgs_out, before.msgsOut),
                            rttMs: l.rtt_ns / 1e6,
                            at: now,
                        });
                    }
                    // Also push updated cumulative counters onto the
                    // snapshot's link rows so tooltips stay fresh.
                    return next;
                });
                // Merge cumulative counters back into snapshot.links.
                setSnapshot((prev) => {
                    if (!prev) return prev;
                    const byKey: Record<string, TopologyLink> = {};
                    for (const l of prev.links ?? []) byKey[edgeKey(l.a, l.b)] = l;
                    for (const l of payload.links) {
                        const k = edgeKey(l.a, l.b);
                        const existing = byKey[k];
                        if (existing) {
                            byKey[k] = {
                                ...existing,
                                bytes_in: l.bytes_in,
                                bytes_out: l.bytes_out,
                                msgs_in: l.msgs_in,
                                msgs_out: l.msgs_out,
                                rtt_ns: l.rtt_ns,
                                up: true,
                            };
                        }
                    }
                    return { ...prev, links: Object.values(byKey) };
                });
            }),
        );

        unsubs.push(
            onNotify(NotifyEvent.TopologyLinkUp, (data) => {
                const payload = data as TopologyLinkUpPayload;
                if (payload.project_id !== projectId) return;
                // Refresh from REST — link_up may add a mesh node we
                // haven't seen yet. Cheap: same endpoint used on mount.
                void queryClient.invalidateQueries({ queryKey: snapshotKey });
            }),
        );

        unsubs.push(
            onNotify(NotifyEvent.TopologyLinkDown, (data) => {
                const payload = data as TopologyLinkDownPayload;
                if (payload.project_id !== projectId) return;
                setSnapshot((prev) => {
                    if (!prev) return prev;
                    return {
                        ...prev,
                        links: (prev.links ?? []).map((l) =>
                            l.a === payload.peer || l.b === payload.peer
                                ? { ...l, up: false }
                                : l,
                        ),
                    };
                });
            }),
        );

        return () => {
            for (const u of unsubs) u();
        };
        // All three are stable — useCallback, useQueryClient and a
        // useMemo on projectId — so naming them does not re-subscribe.
    }, [projectId, setSnapshot, queryClient, snapshotKey]);

    const state = useMemo<TopologyState>(
        () => ({
            snapshot,
            linkRates,
            loading,
            error,
            refetch,
        }),
        [snapshot, linkRates, loading, error, refetch],
    );
    return state;
}

// Re-export for convenience.
export type { TopologyMachine, TopologyMeshNodeRef, TopologyLink };
