import { useQuery } from "@tanstack/react-query";
import { CloudDownload, MonitorPlay } from "lucide-react";
import { type ReactNode } from "react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import PageShell from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { hostHref, hostsHref, projectHref } from "@/layout/nav";
import {
    getFindingsSummary,
    getServerInfo,
    getSessionStats,
    type HostSummary,
    type Project,
    type SessionStats,
} from "@/lib/api";
import { listAllPluginUpdates } from "@/lib/api/agents/plugins";
import { hostName } from "@/lib/hostName";
import { counted, spaced } from "@/lib/nouns";
import { useAlertsSummary } from "@/lib/queries/alerts";
import { useHostSummary } from "@/lib/queries/hosts";
import { useUrgentProblems } from "@/lib/queries/problems";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

import { useAgentUpgradeSummary } from "./fleet/agentUpgrades";
import { type Source, mayUpdatePlugins } from "./overview/attention";
import HostsCard from "./overview/HostsCard";
import NeedsAttention from "./overview/NeedsAttention";
import SessionsChart from "./overview/SessionsChart";
import { type T, useT } from "@/i18n";

const POLL_MS = 30_000;

// ProjectOverview is the page a project opens on: first what needs the
// caller, then how the fleet is doing. Every number is counted by the
// server over the whole project.
export default function ProjectOverview({ project }: { project: Project }) {
    const t = useT();
    const { slug } = project;
    const { sources, stats, info } = useOverview(project.id);

    return (
        <PageShell
            title={project.name}
            actions={
                <>
                    {/* A phone is no display for a wall. */}
                    <Button asChild size="sm" variant="outline" className="max-md:hidden">
                        <Link
                            to={projectHref(slug, "screen")}
                            // Only a click may ask for the full screen; without it the page fills the window.
                            onClick={() => void document.documentElement.requestFullscreen?.().catch(() => undefined)}
                        >
                            <MonitorPlay />
                            {t("overview:bigScreen")}
                        </Link>
                    </Button>
                    {sources.access.can("hosts:enroll") && (
                        <Button asChild size="sm">
                            <Link to={hostsHref(slug, { enroll: "1" })}>
                                <CloudDownload />
                                {t("overview:enroll")}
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
                            title={t("overview:sessions.title")}
                            aside={stats.data && t("overview:sessions.new", { n: stats.data.total })}
                        >
                            <Loaded source={stats} what={t("overview:sessions.these")} height="h-44">
                                {(s) => <SessionsChart hourly={s.hourly} total={s.total} />}
                            </Loaded>
                        </Section>
                    </div>
                </div>
                <div className="contents min-w-0 flex-col gap-8 lg:flex">
                    <Section title={t("overview:fleet.title")}>
                        <DataList
                            className="border-t [&_dd]:text-right [&_dd]:tabular-nums"
                            items={fleetFacts(t, slug, sources.hosts, stats, info)}
                        />
                    </Section>
                    <div className="order-2">
                        <Section title={t("overview:top.title")} aside={t("overview:top.aside")}>
                            <Loaded source={stats} what={t("overview:top.these")}>
                                {(s) => <TopHosts slug={slug} hosts={s.top_hosts} />}
                            </Loaded>
                        </Section>
                    </div>
                    <div className="order-2">
                        <Section
                            title={t("overview:recent.title")}
                            aside={
                                <Link to={projectHref(slug, "activity/sessions")} className="hover:underline">
                                    {t("overview:recent.all")}
                                </Link>
                            }
                        >
                            <Loaded source={stats} what={t("overview:recent.these")} height="h-44">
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
    const access = useAccess(projectID);
    const hosts = useHostSummary(projectID, POLL_MS);
    const findings = useQuery({
        queryKey: qk.findingsSummary(projectID),
        queryFn: () => getFindingsSummary(projectID),
        refetchInterval: POLL_MS,
    });
    const alerts = useAlertsSummary(projectID);
    const problems = useUrgentProblems(projectID, access.can("inventory:read"));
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

    return { sources: { access, hosts, findings, problems, alerts, agents, plugins }, stats, info };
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
    const t = useT();
    if (source.data !== undefined) return children(source.data);
    if (source.error) {
        return <InlineError what={t("common:state.failed", { what: spaced(what) })} error={source.error} onRetry={source.refetch} />;
    }
    return <Skeleton className={height} data-testid="overview-skeleton" />;
}

function fleetFacts(
    t: T,
    slug: string,
    hosts: Source<HostSummary>,
    stats: Source<SessionStats>,
    info: Source<{ public_addr: string }>,
) {
    const fact = <T,>(source: Source<T>, value: (data: T) => ReactNode): ReactNode => {
        if (source.data !== undefined) return value(source.data);
        if (source.error) return <span className="text-text-secondary">{t("common:state.failedShort")}</span>;
        return <Skeleton className="ml-auto h-5 w-20" data-testid="overview-skeleton" />;
    };
    const h = hosts.data;
    const gone = h ? h.offline - h.recently_offline : 0;
    return [
        { label: t("common:host.online"), value: fact(hosts, (d) => t("overview:fleet.online", { online: d.online, count: d.approved })) },
        ...(h && h.waiting > 0 ? [{ label: t("common:host.waiting"), value: counted(t, "host", h.waiting, h.waiting) }] : []),
        // Away for so long that "Needs attention" leaves them out.
        ...(h && gone > 0
            ? [
                  {
                      label: t("overview:fleet.offlineFor", { count: h.recently_offline_days }),
                      value: (
                          <Link to={hostsHref(slug, { status: "offline" })} className="hover:underline">
                              {counted(t, "host", gone, gone)}
                          </Link>
                      ),
                  },
              ]
            : []),
        { label: t("overview:fleet.live"), value: fact(stats, (d) => d.live) },
        { label: t("overview:fleet.ingress"), value: fact(info, (d) => (d.public_addr ? <Mono size="sm">{d.public_addr}</Mono> : "—")) },
    ];
}

function NoSessions() {
    const t = useT();
    return <p className="text-sm text-text-secondary">{t("overview:sessions.none")}</p>;
}

function TopHosts({ slug, hosts }: { slug: string; hosts: SessionStats["top_hosts"] }) {
    const t = useT();
    if (hosts.length === 0) return <NoSessions />;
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
                        <span className="sr-only"> {t("common:nouns.session", { count: 2 })}</span>
                    </span>
                </li>
            ))}
        </ol>
    );
}

function RecentActivity({ slug, events }: { slug: string; events: SessionStats["recent"] }) {
    const t = useT();
    if (events.length === 0) return <NoSessions />;
    return (
        <ul className="text-sm">
            {events.map((e) => (
                <li key={`${e.session_id}|${e.closed}`} className="flex h-9 items-center gap-2 border-t">
                    <StatusDot tone={e.closed ? "neutral" : "success"} />
                    <HostLink slug={slug} host={e} />
                    <span className="shrink-0 text-text-secondary">{e.closed ? t("overview:recent.closed") : t("overview:recent.opened")}</span>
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
