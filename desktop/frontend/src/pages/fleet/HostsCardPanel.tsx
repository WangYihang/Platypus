import { useCallback, useEffect, useMemo } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { useNavigate } from "react-router-dom";

import EmptyState from "../../components/EmptyState";
import LoadMoreButton from "@/components/LoadMoreButton";
import { useCurrentProject } from "../../layout/ProjectShell";
import { space } from "../../layout/theme";
import { type Host, type InstallArtifactListItem, listInstallArtifacts, MAX_PAGE_LIMIT } from "../../lib/api";
import { qk } from "../../lib/queryKeys";
import { useProjectHosts } from "../../lib/queries/hosts";
import { humanizeError } from "../../lib/humanizeError";

import CardGridSkeleton from "./cards/CardGridSkeleton";
import EnrollAgentTile from "./cards/EnrollAgentTile";
import HostCard from "./cards/HostCard";
import PendingArtifactCard from "./cards/PendingArtifactCard";
import { useApprovalMutations } from "./cards/useApprovalMutations";
import { upgradeRowsByHostID, useAgentUpgradeSummary } from "./agentUpgrades";
import { fleetHasPending, fleetPollInterval, useHostsPush } from "./fleetPolling";
import HostsFilterToolbar from "./HostsFilterToolbar";
import { type HostSearchField, noMatchDescription, useHostListFilter } from "./useHostListFilter";

const searchFields: readonly HostSearchField[] = ["hostname", "primary_alias", "os", "machine_id", "primary_ip"];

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
        // Pending links are the newest: one full page holds them.
        queryFn: () =>
            listInstallArtifacts(project.id, false, { limit: MAX_PAGE_LIMIT }).then((p) => p.items),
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

    const filter = useHostListFilter(hosts, searchFields);
    const { query, tagFilter, filterTags, filtered: filteredHosts, filtering, shown } = filter;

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
            <HostsFilterToolbar
                projectID={project.id}
                hosts={hosts}
                filter={filter}
                placeholder="Search hostname, alias, OS, IP"
                loading={loading}
                onRefresh={refresh}
            />
            <div style={{ flex: 1, overflow: "auto", padding: space[8] }}>
                {hosts === null ? (
                    <CardGridSkeleton />
                ) : noResults ? (
                    <EmptyState
                        title="No matches"
                        description={noMatchDescription(
                            query,
                            filterTags,
                            `No host or pending enrollment matches "${query}".`,
                        )}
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
                        {shown.visible.map((h) => (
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
                {shown.remaining > 0 && (
                    <LoadMoreButton onClick={shown.more} label={`Show more (${shown.remaining} more)`} />
                )}
            </div>
        </div>
    );
}
