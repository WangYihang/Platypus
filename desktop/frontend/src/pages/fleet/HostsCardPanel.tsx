import { useCallback, useEffect, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { useNavigate } from "react-router-dom";

import EmptyState from "../../components/EmptyState";
import FilterToolbar from "../../components/FilterToolbar";
import { useCurrentProject } from "../../layout/ProjectShell";
import { space } from "../../layout/theme";
import { type Host, type InstallArtifactListItem, listInstallArtifacts } from "../../lib/api";
import { qk } from "../../lib/queryKeys";
import { useProjectHosts } from "../../lib/queries/hosts";
import { humanizeError } from "../../lib/humanizeError";
import { hostOnline } from "../../lib/time";

import CardGridSkeleton from "./cards/CardGridSkeleton";
import EnrollAgentTile from "./cards/EnrollAgentTile";
import HostCard from "./cards/HostCard";
import PendingArtifactCard from "./cards/PendingArtifactCard";
import { useApprovalMutations } from "./cards/useApprovalMutations";
import { upgradeRowsByHostID, useAgentUpgradeSummary } from "./agentUpgrades";
import { fleetHasPending, fleetPollInterval, useHostsPush } from "./fleetPolling";
import BulkActionsMenu from "./bulk/BulkActionsMenu";
import TagFilterMenu from "./tags/TagFilterMenu";
import { hostMatchesTags, tagOptions } from "./tags/hostTags";
import { useHostTagFilter } from "./tags/useHostTagFilter";

// HostsCardPanel renders the Fleet inventory as a responsive grid of
// cards. After the 2026-04 enrollment IA pass, the grid composes
// three card kinds (in this order):
//
//   1. EnrollAgentTile      — always-on "+" entry to the wizard,
//                              first tile so an empty fleet still
//                              shows an action card.
//   2. PendingArtifactCard  — install command issued but the agent
//                              hasn't dialled back yet. Shows a
//                              countdown + revoke control.
//   3. HostCard             — real host. When approval_status is
//                              "pending", the card carries inline
//                              Approve / Reject buttons (no need to
//                              jump to /fleet/approvals for the
//                              common single-host case).
//
// The two underlying queries (hosts, install artifacts) poll so the
// visual transition `pending placeholder` → `pending host with approve
// buttons` → `approved host` happens without manual refresh: fast
// while something is pending, slowly otherwise, and at once when the
// server pushes a host-list change (see fleetPolling.ts).
export default function HostsCardPanel() {
    const project = useCurrentProject();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [query, setQuery] = useState("");

    const artifactsKey = useMemo(() => ["installArtifactsActive", project.id] as const, [project.id]);
    const refresh = useCallback(() => {
        void queryClient.invalidateQueries({ queryKey: qk.hosts(project.id) });
        void queryClient.invalidateQueries({ queryKey: artifactsKey });
    }, [queryClient, project.id, artifactsKey]);
    const pushed = useHostsPush(project.id, refresh);
    // Read from the cache so the interval can be chosen before the
    // queries below are declared; they re-render this on new data.
    const pending = fleetHasPending(
        queryClient.getQueryData<Host[]>(qk.hosts(project.id)),
        queryClient.getQueryData<InstallArtifactListItem[]>(artifactsKey),
    );
    const pollMs = fleetPollInterval({ pending, pushed });

    const hostsQuery = useProjectHosts(project.id, {
        refetchInterval: pollMs,
    });
    const { data: upgrades } = useAgentUpgradeSummary(project.id);
    const upgradeByHost = useMemo(() => upgradeRowsByHostID(upgrades), [upgrades]);
    const artifactsQuery = useQuery({
        queryKey: artifactsKey,
        queryFn: () => listInstallArtifacts(project.id, false),
        refetchInterval: pollMs,
    });

    const hosts = hostsQuery.data ?? null;
    // useMemo so the identity is stable across renders: this feeds
    // effect and memo dependency arrays below, and `?? []` alone
    // hands them a fresh array every time, which defeats the
    // memoisation entirely and re-runs the effects on every render.
    const artifacts = useMemo(() => artifactsQuery.data ?? [], [artifactsQuery.data]);

    useEffect(() => {
        if (hostsQuery.error) {
            toast.error(`load hosts: ${humanizeError(hostsQuery.error)}`);
        }
    }, [hostsQuery.error]);

    const tagFilter = useHostTagFilter();
    const filterTags = tagFilter.tags;
    const filteredHosts = useMemo(() => {
        if (!hosts) return null;
        const q = query.trim().toLowerCase();
        return hosts.filter(
            (h) =>
                hostMatchesTags(h, filterTags) &&
                (!q ||
                    [h.hostname, h.primary_alias, h.os, h.machine_id, h.primary_ip]
                        .filter(Boolean)
                        .some((v) => String(v).toLowerCase().includes(q))),
        );
    }, [hosts, query, filterTags]);
    const allTags = useMemo(() => tagOptions(hosts ?? []), [hosts]);
    const filtering = query.trim().length > 0 || filterTags.length > 0;

    // Pending placeholders only show when the operator isn't
    // filtering. They have no hostname / IP / OS / tags to match
    // against; if the operator is searching, hiding them keeps the
    // result set honest.
    const pendingArtifacts = useMemo(() => {
        if (filtering) return [];
        return artifacts.filter(
            (a) => a.status === "pending" && !a.consumed_at,
        );
    }, [artifacts, filtering]);

    const onlineCount = hosts?.filter((h) => hostOnline(h)).length ?? 0;
    const loading = hostsQuery.isFetching || artifactsQuery.isFetching;

    const { approveMu, rejectMu } = useApprovalMutations(project.id);

    const noResults =
        hosts !== null &&
        filteredHosts !== null &&
        filteredHosts.length === 0 &&
        pendingArtifacts.length === 0 &&
        filtering;

    return (
        <div style={{ display: "flex", flexDirection: "column", height: "100%" }}>
            <FilterToolbar
                search={{
                    value: query,
                    onChange: setQuery,
                    placeholder: "Search hostname, alias, OS, IP",
                    minWidth: 280,
                }}
                filters={
                    <>
                        <TagFilterMenu
                            options={allTags}
                            active={filterTags}
                            onToggle={tagFilter.toggle}
                            onClear={tagFilter.clear}
                        />
                        <BulkActionsMenu projectID={project.id} hosts={filteredHosts} tags={filterTags} />
                    </>
                }
                count={
                    hosts === null
                        ? "Loading…"
                        : `${filterTags.length > 0 ? `${filteredHosts?.length ?? 0} of ` : ""}${hosts.length} total · ${onlineCount} online`
                }
                refreshLoading={loading}
                onRefresh={refresh}
            />
            <div style={{ flex: 1, overflow: "auto", padding: space[8] }}>
                {hosts === null ? (
                    <CardGridSkeleton />
                ) : noResults ? (
                    <EmptyState
                        title="No matches"
                        description={
                            filterTags.length > 0
                                ? `No host${query.trim() ? ` matching "${query}"` : ""} carries all of: ${filterTags.join(", ")}.`
                                : `No host or pending enrollment matches "${query}".`
                        }
                    />
                ) : (
                    <div
                        data-testid="fleet-cards-grid"
                        style={{
                            display: "grid",
                            gridTemplateColumns:
                                "repeat(auto-fill, minmax(280px, 1fr))",
                            gap: space[3],
                        }}
                    >
                        <EnrollAgentTile />
                        {pendingArtifacts.map((a) => (
                            <PendingArtifactCard
                                key={a.download_id}
                                projectID={project.id}
                                artifact={a}
                                invalidationKey={artifactsKey}
                            />
                        ))}
                        {(filteredHosts ?? []).map((h) => (
                            <HostCard
                                key={h.id}
                                host={h}
                                upgrade={upgradeByHost.get(h.id)}
                                activeTags={filterTags}
                                onToggleTag={tagFilter.toggle}
                                latestAgentVersion={
                                    upgrades?.latest_agent_version || undefined
                                }
                                approving={
                                    approveMu.isPending &&
                                    approveMu.variables?.hid === h.id
                                }
                                rejecting={
                                    rejectMu.isPending &&
                                    rejectMu.variables?.hid === h.id
                                }
                                onApprove={() =>
                                    approveMu.mutate({ hid: h.id, reason: "" })
                                }
                                onReject={() =>
                                    rejectMu.mutate({ hid: h.id, reason: "" })
                                }
                                onOpen={() =>
                                    navigate(
                                        `/projects/${project.slug}/hosts/${h.id}/files`,
                                    )
                                }
                            />
                        ))}
                    </div>
                )}
            </div>
        </div>
    );
}
