import { useMemo } from "react";
import { Monitor, Users } from "lucide-react";
import { Link, useNavigate } from "react-router-dom";
import { useQueryClient, useQuery } from "@tanstack/react-query";

import { Button } from "@/components/ui/button";

import ActivityFeed, { ActivityItem } from "../components/ActivityFeed";
import AutoGrid from "../components/AutoGrid";
import BarChartCard, { BarPoint } from "../components/charts/BarChartCard";
import Card from "../components/Card";
import { Skeleton } from "@/components/ui/skeleton";
import LineChartCard, { LinePoint } from "../components/charts/LineChartCard";
import MetricCard from "../components/MetricCard";
import Mono from "../components/Mono";
import PageShell from "../components/PageShell";
import RefreshButton from "../components/RefreshButton";
import { font, palette, radius, space } from "../layout/theme";
import {
    Host,
    Project,
    SessionRow,
    getServerInfo,
    getSessionStats,
    listProjectSessions,
} from "../lib/api";
import { humanizeError } from "../lib/humanizeError";
import { qk } from "../lib/queryKeys";
import { useProjectHosts } from "../lib/queries/hosts";
import { fromNow, hostCounts } from "../lib/time";

// RECENT_SESSIONS is how many sessions the activity feed shows.
const RECENT_SESSIONS = 10;

interface Props {
    project: Project;
    onOpenMembers?: () => void;
}

// ProjectOverview is the dashboard at /projects/:slug/overview. Four
// KPI tiles (hosts / online / ingress / live sessions), a 24h sessions
// line chart, top-hosts bar, recent activity feed, and a quick-actions
// row at the bottom. The unified ingress means there's only one
// public endpoint agents dial, so the old per-listener mini-list has
// been retired.
export default function ProjectOverview({ project, onOpenMembers }: Props) {
    const navigate = useNavigate();
    const { publicAddr, hosts, stats, recent, loading, error, refresh } = useOverviewData(project.id);

    const linePoints = useMemo<LinePoint[]>(() => (stats?.hourly ?? []).map(hourPoint), [stats]);

    const barPoints = useMemo<BarPoint[]>(
        () =>
            (stats?.top_hosts ?? []).map((h) => ({
                label: h.alias || h.hostname || h.host_id.slice(0, 8),
                value: h.count,
            })),
        [stats],
    );

    const activity = useMemo<ActivityItem[]>(() => {
        if (!recent || !hosts) return [];
        const hostLabel = (id: string) => {
            const h = hosts.find((x) => x.id === id);
            return h?.primary_alias || h?.hostname || h?.machine_id?.slice(0, 8) || id.slice(0, 8);
        };
        return recent.map((s) => ({
                id: s.id,
                when: fromNow(s.connected_at),
                status: s.disconnected_at
                    ? ("offline" as const)
                    : ("online" as const),
                actor: <Mono>{s.id.slice(0, 8)}</Mono>,
                verb: s.disconnected_at ? "closed on" : "opened on",
                target: <span style={{ color: palette.textPrimary }}>{hostLabel(s.host_id)}</span>,
                onClick: () =>
                    navigate(`/projects/${project.slug}/hosts/${s.host_id}/files`),
            }));
    }, [recent, hosts, navigate, project.slug]);

    return (
        <PageShell
            title={project.name}
            subtitle={
                <>
                    <Mono color={palette.textMuted}>
                        {project.slug}
                    </Mono>{" "}
                    · overview
                </>
            }
            actions={
                <>
                    <RefreshButton loading={loading} onClick={refresh} />
                    {onOpenMembers && (
                        <Button size="sm" variant="outline" onClick={onOpenMembers}>
                            <Users className="size-3.5" />
                            Members
                        </Button>
                    )}
                </>
            }
            bodyPadding={8}
        >
                {error && (
                    <div
                        style={{
                            marginBottom: space[4],
                            padding: `${space[3]} ${space[4]}`,
                            border: `1px solid ${palette.danger}`,
                            borderRadius: radius.md,
                            color: palette.danger,
                            fontSize: font.size.sm,
                        }}
                    >
                        {humanizeError(error)}
                    </div>
                )}

                {hosts === null || stats === null || recent === null ? (
                    <ProjectOverviewSkeleton />
                ) : (
                <>
                <OverviewTiles slug={project.slug} hosts={hosts} live={stats.live} />

                <div
                    style={{
                        display: "grid",
                        gridTemplateColumns: "minmax(0, 2fr) minmax(0, 1fr)",
                        gap: space[3],
                        marginBottom: space[6],
                    }}
                >
                    <LineChartCard
                        title="Sessions (last 24h)"
                        hint="New sessions per hour, across every host."
                        seriesLabel="Sessions per hour"
                        data={linePoints}
                    />
                    <BarChartCard
                        title="Top hosts (24h)"
                        seriesLabel="Sessions per host"
                        data={barPoints}
                    />
                </div>

                <div
                    style={{
                        display: "grid",
                        gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)",
                        gap: space[3],
                        marginBottom: space[6],
                    }}
                >
                    <Card header="Ingress" padding={0}>
                        <div
                            style={{
                                padding: space[5],
                                color: palette.textSecondary,
                                fontSize: font.size.sm,
                                lineHeight: 1.6,
                            }}
                        >
                            Agents dial a single TLS port (ALPN-multiplexed) and
                            enrol with a project-scoped PAT. The ingress address
                            below is what the install script and mesh bootstrap
                            hand out:
                            <div style={{ marginTop: space[3] }}>
                                <Mono>{publicAddr || "— not reported —"}</Mono>
                            </div>
                        </div>
                    </Card>

                    <Card header="Recent activity">
                        <ActivityFeed
                            items={activity}
                            emptyHint="No sessions in the last 24h."
                        />
                    </Card>
                </div>

                <Card header="Quick actions">
                    <AutoGrid minSize={240} gap={3}>
                        <QuickAction
                            icon={<Monitor className="size-4" />}
                            title="Open Hosts"
                            description="List and topology views of every host in this project."
                            onClick={() => navigate(`/projects/${project.slug}/hosts`)}
                        />
                        {onOpenMembers && (
                            <QuickAction
                                icon={<Users className="size-4" />}
                                title="Invite members"
                                description="Grant operator or viewer access to other users."
                                onClick={onOpenMembers}
                            />
                        )}
                    </AutoGrid>
                </Card>
                </>
                )}
        </PageShell>
    );
}

// useOverviewData reads what the dashboard shows. hosts, stats and
// recent are null until their first answer.
function useOverviewData(projectID: string) {
    const queryClient = useQueryClient();

    const serverInfoQuery = useQuery({
        queryKey: qk.serverInfo(),
        queryFn: () => getServerInfo(),
    });
    const hostsQuery = useProjectHosts(projectID);
    // The figures and charts are counted by the server (#526); the
    // activity feed only needs the newest few sessions. Both refresh
    // with qk.projectSessions.
    const statsQuery = useQuery({
        queryKey: qk.sessionStats(projectID),
        queryFn: () => getSessionStats(projectID),
    });
    const recentQuery = useQuery({
        queryKey: [...qk.projectSessions(projectID), "recent"] as const,
        queryFn: () => {
            const since = new Date(Date.now() - 24 * 60 * 60 * 1000);
            return listProjectSessions(projectID, { since, limit: RECENT_SESSIONS });
        },
    });

    const publicAddr = serverInfoQuery.data?.public_addr || "";
    const hosts: Host[] | null = hostsQuery.data ?? null;
    const stats = statsQuery.data ?? null;
    const recent: SessionRow[] | null = recentQuery.data?.items ?? null;
    const loading =
        serverInfoQuery.isFetching ||
        hostsQuery.isFetching ||
        statsQuery.isFetching ||
        recentQuery.isFetching;
    const error =
        serverInfoQuery.error ?? hostsQuery.error ?? statsQuery.error ?? recentQuery.error ?? null;

    function refresh() {
        void queryClient.invalidateQueries({ queryKey: qk.serverInfo() });
        void queryClient.invalidateQueries({ queryKey: qk.hosts(projectID) });
        void queryClient.invalidateQueries({ queryKey: qk.projectSessions(projectID) });
    }

    return { publicAddr, hosts, stats, recent, loading, error, refresh };
}

// OverviewTiles is the row of headline figures. Hosts waiting for
// approval get a tile of their own, and only while there are any.
function OverviewTiles({ slug, hosts, live }: { slug: string; hosts: Host[]; live: number }) {
    const { online, pending } = hostCounts(hosts);
    const approved = hosts.length - pending;
    return (
        <AutoGrid minSize={220} gap={3} style={{ marginBottom: space[6] }}>
            <MetricCard label="Hosts" value={hosts.length} />
            <MetricCard
                label="Online now"
                value={online}
                accent={online > 0 ? "success" : "default"}
                hint={
                    approved > 0
                        ? `${online} of ${approved} hosts reachable`
                        : undefined
                }
            />
            {/* Ingress is an address, not a stat — surfaced in
                the dedicated "Ingress" Card below the chart row
                instead of a KPI tile. Mixing host:port into the
                same big-number slot wrecked the grid rhythm. */}
            <MetricCard
                label="Live sessions"
                value={live}
                accent={live > 0 ? "success" : "default"}
            />
            {pending > 0 && (
                <MetricCard
                    label="Pending approval"
                    value={pending}
                    accent="warning"
                    hint={
                        <Link
                            to={`/projects/${slug}/enrollment/approvals`}
                            className="underline underline-offset-2"
                        >
                            Review waiting hosts
                        </Link>
                    }
                />
            )}
        </AutoGrid>
    );
}

// ProjectOverviewSkeleton matches the populated layout: a 3-tile KPI
// grid, a 2:1 chart row, a 1:1 ingress / activity row. Same column
// shapes as the loaded view so the loaded ↔ loading transition is a
// content swap with no layout pop. Tagged
// data-testid="overview-skeleton" so the spec can detect the
// loading state without depending on Tailwind class names.
function ProjectOverviewSkeleton() {
    return (
        <>
            <AutoGrid minSize={220} gap={3} style={{ marginBottom: space[6] }}>
                {Array.from({ length: 3 }).map((_, i) => (
                    <Card key={i} padding={5} data-testid="overview-skeleton">
                        <div style={{ display: "flex", flexDirection: "column", gap: space[2] }}>
                            <Skeleton className="h-3 w-16" />
                            <Skeleton className="h-7 w-20" />
                            <Skeleton className="h-3 w-32" />
                        </div>
                    </Card>
                ))}
            </AutoGrid>
            <div
                style={{
                    display: "grid",
                    gridTemplateColumns: "minmax(0, 2fr) minmax(0, 1fr)",
                    gap: space[3],
                    marginBottom: space[6],
                }}
            >
                <Card padding={5} data-testid="overview-skeleton">
                    <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                        <Skeleton className="h-4 w-40" />
                        <Skeleton className="h-3 w-56" />
                        <Skeleton className="h-40 w-full" />
                    </div>
                </Card>
                <Card padding={5} data-testid="overview-skeleton">
                    <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                        <Skeleton className="h-4 w-32" />
                        <Skeleton className="h-40 w-full" />
                    </div>
                </Card>
            </div>
            <div
                style={{
                    display: "grid",
                    gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)",
                    gap: space[3],
                    marginBottom: space[6],
                }}
            >
                <Card padding={5} data-testid="overview-skeleton">
                    <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                        <Skeleton className="h-4 w-24" />
                        <Skeleton className="h-3 w-3/4" />
                        <Skeleton className="h-3 w-1/2" />
                    </div>
                </Card>
                <Card padding={5} data-testid="overview-skeleton">
                    <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                        <Skeleton className="h-4 w-32" />
                        <Skeleton className="h-3 w-full" />
                        <Skeleton className="h-3 w-5/6" />
                        <Skeleton className="h-3 w-2/3" />
                    </div>
                </Card>
            </div>
        </>
    );
}

function QuickAction({
    icon,
    title,
    description,
    onClick,
}: {
    icon: React.ReactNode;
    title: string;
    description: string;
    onClick: () => void;
}) {
    return (
        <button
            type="button"
            onClick={onClick}
            style={{
                display: "flex",
                flexDirection: "column",
                gap: space[2],
                padding: space[5],
                background: palette.main,
                border: `1px solid ${palette.border}`,
                borderRadius: radius.md,
                cursor: "pointer",
                textAlign: "left",
                transition: "border-color 120ms ease",
            }}
            onMouseEnter={(e) => (e.currentTarget.style.borderColor = palette.borderStrong)}
            onMouseLeave={(e) => (e.currentTarget.style.borderColor = palette.border)}
        >
            <div style={{ color: palette.textPrimary, fontSize: font.size.lg }}>{icon}</div>
            <div style={{ color: palette.textPrimary, fontWeight: 600, fontSize: font.size.base }}>
                {title}
            </div>
            <div style={{ color: palette.textSecondary, fontSize: font.size.xs, lineHeight: 1.5 }}>
                {description}
            </div>
        </button>
    );
}

// hourPoint labels an hourly count with the local time it starts at.
function hourPoint({ start, count }: { start: string; count: number }): LinePoint {
    const at = new Date(start);
    const label = at.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
    return { label, value: count, ts: at.getTime() };
}
