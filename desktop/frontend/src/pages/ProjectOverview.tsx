import { useQuery, useQueryClient } from "@tanstack/react-query";
import { CloudDownload } from "lucide-react";
import { type ReactNode, useState } from "react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import PageShell from "@/components/PageShell";
import RefreshButton from "@/components/RefreshButton";
import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { hostHref, hostsHref, projectHref } from "@/layout/nav";
import {
    getFindingsSummary,
    getHostSummary,
    getServerInfo,
    getSessionStats,
    type HostSummary,
    type Project,
    type SessionStats,
} from "@/lib/api";
import { listAllPluginUpdates } from "@/lib/api/agents/plugins";
import { getSessionUser } from "@/lib/auth";
import { hostName } from "@/lib/hostName";
import { useAlertsSummary } from "@/lib/queries/alerts";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

import { plural, useAgentUpgradeSummary } from "./fleet/agentUpgrades";
import { type Source, mayUpdatePlugins } from "./overview/attention";
import HostsCard from "./overview/HostsCard";
import NeedsAttention from "./overview/NeedsAttention";
import SessionsChart from "./overview/SessionsChart";

const POLL_MS = 30_000;

// ProjectOverview is the page a project opens on: first what needs the
// caller, then how the fleet is doing. Every number is counted by the
// server over the whole project.
export default function ProjectOverview({ project }: { project: Project }) {
    const { slug } = project;
    const { sources, stats, info, refresh, refreshing } = useOverview(project.id);

    return (
        <PageShell
            title={project.name}
            actions={
                <>
                    <RefreshButton iconOnly loading={refreshing} onClick={refresh} />
                    {sources.access.can("hosts:enroll") && (
                        <Button asChild size="sm">
                            <Link to={hostsHref(slug, { enroll: "1" })}>
                                <CloudDownload />
                                Enroll agent
                            </Link>
                        </Button>
                    )}
                </>
            }
        >
            {/* Two columns, each as high as its own content. On a phone they
                are one: what needs attention, the fleet, the hosts, the rest. */}
            <div className="flex flex-col gap-8 pt-2 lg:grid lg:grid-cols-[minmax(0,1fr)_340px] lg:gap-x-10">
                <div className="contents min-w-0 flex-col gap-8 lg:flex">
                    <NeedsAttention project={project} sources={sources} />
                    <div className="order-1 empty:hidden">
                        <HostsCard project={project} hosts={sources.hosts} />
                    </div>
                    <div className="order-2">
                        <Section
                            title="Sessions, last 24 hours"
                            aside={stats.data && `${stats.data.total} new, by hour`}
                        >
                            <Loaded source={stats} what="the sessions" height="h-44">
                                {(s) => <SessionsChart hourly={s.hourly} total={s.total} />}
                            </Loaded>
                        </Section>
                    </div>
                </div>
                <div className="contents min-w-0 flex-col gap-8 lg:flex">
                    <Section title="Fleet">
                        <DataList
                            className="border-t [&_dd]:text-right [&_dd]:tabular-nums"
                            items={fleetFacts(slug, sources.hosts, stats, info)}
                        />
                    </Section>
                    <div className="order-2">
                        <Section title="Top hosts" aside="Sessions, 24h">
                            <Loaded source={stats} what="the top hosts">
                                {(s) => <TopHosts slug={slug} hosts={s.top_hosts} />}
                            </Loaded>
                        </Section>
                    </div>
                    <div className="order-2">
                        <Section
                            title="Recent activity"
                            aside={
                                <Link to={projectHref(slug, "activity/sessions")} className="hover:underline">
                                    All activity
                                </Link>
                            }
                        >
                            <Loaded source={stats} what="recent activity" height="h-44">
                                {(s) => <RecentActivity slug={slug} events={s.recent} />}
                            </Loaded>
                        </Section>
                    </div>
                </div>
            </div>
        </PageShell>
    );
}

// useOverview reads what the page shows, each part on its own so that one
// failure leaves the rest. What only some may act on is asked for only
// by them.
function useOverview(projectID: string) {
    const qc = useQueryClient();
    const access = useAccess(projectID);
    const hosts = useQuery({
        queryKey: qk.hostSummary(projectID),
        queryFn: () => getHostSummary(projectID),
        refetchInterval: POLL_MS,
    });
    const findings = useQuery({
        queryKey: qk.findingsSummary(projectID),
        queryFn: () => getFindingsSummary(projectID),
        refetchInterval: POLL_MS,
    });
    const alerts = useAlertsSummary(projectID);
    const agents = useAgentUpgradeSummary(access.can("hosts:upgrade") ? projectID : "");
    const plugins = useQuery({
        queryKey: qk.pluginUpdates(projectID),
        queryFn: () => listAllPluginUpdates(projectID),
        enabled: mayUpdatePlugins(access),
    });
    const stats = useQuery({
        queryKey: qk.sessionStats(projectID),
        queryFn: () => getSessionStats(projectID),
        refetchInterval: POLL_MS,
    });
    const info = useQuery({ queryKey: qk.serverInfo(), queryFn: getServerInfo });

    const [refreshing, setRefreshing] = useState(false);
    async function refresh() {
        setRefreshing(true);
        const keys = [
            qk.access(getSessionUser()?.id, projectID),
            qk.hostSummary(projectID),
            // Only the one that is shown is loaded again.
            qk.hostPlaces(projectID),
            qk.topology(projectID),
            qk.findingsSummary(projectID),
            qk.alertsSummary(projectID),
            qk.agentUpgradeSummary(projectID),
            qk.pluginUpdates(projectID),
            qk.sessionStats(projectID),
            qk.serverInfo(),
        ];
        await Promise.all(keys.map((queryKey) => qc.invalidateQueries({ queryKey })));
        setRefreshing(false);
    }

    return { sources: { access, hosts, findings, alerts, agents, plugins }, stats, info, refresh, refreshing };
}

// Loaded is a part of the page once its source has answered, and says so
// when that failed.
function Loaded<T>({
    source,
    what,
    height = "h-24",
    children,
}: {
    source: Source<T>;
    what: string;
    height?: string;
    children: (data: T) => ReactNode;
}) {
    if (source.data !== undefined) return children(source.data);
    if (source.error) {
        return <InlineError what={`Could not load ${what}`} error={source.error} onRetry={source.refetch} />;
    }
    return <Skeleton className={height} data-testid="overview-skeleton" />;
}

function fleetFacts(
    slug: string,
    hosts: Source<HostSummary>,
    stats: Source<SessionStats>,
    info: Source<{ public_addr: string }>,
) {
    const fact = <T,>(source: Source<T>, value: (data: T) => ReactNode): ReactNode => {
        if (source.data !== undefined) return value(source.data);
        if (source.error) return <span className="text-text-secondary">Could not load</span>;
        return <Skeleton className="ml-auto h-5 w-20" data-testid="overview-skeleton" />;
    };
    const h = hosts.data;
    const gone = h ? h.offline - h.recently_offline : 0;
    return [
        { label: "Online", value: fact(hosts, (d) => `${d.online} of ${plural(d.approved, "host")}`) },
        // Away for so long that "Needs attention" leaves them out.
        ...(h && gone > 0
            ? [
                  {
                      label: `Offline > ${h.recently_offline_days} days`,
                      value: (
                          <Link to={hostsHref(slug, { status: "offline" })} className="hover:underline">
                              {plural(gone, "host")}
                          </Link>
                      ),
                  },
              ]
            : []),
        { label: "Live sessions", value: fact(stats, (d) => d.live) },
        { label: "Ingress", value: fact(info, (d) => (d.public_addr ? <Mono size="sm">{d.public_addr}</Mono> : "—")) },
    ];
}

const NO_SESSIONS = <p className="text-sm text-text-secondary">No sessions in the last 24 hours.</p>;

function TopHosts({ slug, hosts }: { slug: string; hosts: SessionStats["top_hosts"] }) {
    if (hosts.length === 0) return NO_SESSIONS;
    const most = Math.max(...hosts.map((h) => h.count));
    return (
        <ol className="text-sm">
            {hosts.map((h) => (
                <li key={h.host_id} className="flex h-7 items-center gap-3">
                    <HostLink slug={slug} host={h} className="w-24" />
                    <span aria-hidden className="h-1 flex-1 overflow-hidden rounded-pill bg-border">
                        <span
                            className="block h-full rounded-pill bg-text-secondary"
                            style={{ width: `${(h.count / most) * 100}%` }}
                        />
                    </span>
                    <span className="min-w-5 text-right text-text-secondary tabular-nums">
                        {h.count}
                        <span className="sr-only"> sessions</span>
                    </span>
                </li>
            ))}
        </ol>
    );
}

function RecentActivity({ slug, events }: { slug: string; events: SessionStats["recent"] }) {
    if (events.length === 0) return NO_SESSIONS;
    return (
        <ul className="text-sm">
            {events.map((e) => (
                <li key={`${e.session_id}|${e.closed}`} className="flex h-9 items-center gap-2 border-t">
                    <StatusDot tone={e.closed ? "neutral" : "success"} />
                    <HostLink slug={slug} host={e} />
                    <span className="shrink-0 text-text-secondary">session {e.closed ? "closed" : "opened"}</span>
                    <RelativeTime value={e.at} className="ml-auto shrink-0 text-text-secondary" />
                </li>
            ))}
        </ul>
    );
}

function HostLink({
    slug,
    host,
    className = "",
}: {
    slug: string;
    host: { host_id: string; hostname: string; alias: string };
    className?: string;
}) {
    const name = hostName({ id: host.host_id, hostname: host.hostname, primary_alias: host.alias });
    return (
        <Link
            to={hostHref(slug, host.host_id)}
            title={name}
            className={`truncate font-medium hover:underline ${className}`}
        >
            {name}
        </Link>
    );
}
