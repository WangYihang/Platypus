import { type ReactNode, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router-dom";

import Disclosure from "@/components/Disclosure";
import LoadLater from "@/components/LoadLater";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import StatusDot from "@/components/StatusDot";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import Redirect, { Goto } from "@/layout/Redirect";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostName } from "@/lib/hostName";
import { hostHref } from "@/layout/nav";
import { type Host, type Preparation, getHost, getHostSysInfo, listHostSessions, listProjectActivities } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useInstalledPluginIDs, usePluginReports } from "@/lib/installedPlugins";
import { accessOnHost } from "@/lib/lookOnly";
import type { Access } from "@/lib/permissions";
import PrepareBar from "@/preparation/PrepareBar";
import { installedSoFar, isNew } from "@/preparation/state";
import { useAwaited, useGoOn, usePhase } from "@/preparation/usePhase";
import { usePreparation } from "@/preparation/usePreparation";
import { qk } from "@/lib/queryKeys";
import { clockTime, hostOnline, hostPending } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";
import { logHost, useTerminals } from "@/terminal/terminals";

import { ApproveButton, PendingConflict, Reinstalled, RejectButton } from "./fleet/HostConflict";
import { useApprovalMutations } from "./fleet/useApprovalMutations";
import { HostContextProvider } from "./host/HostContext";
import HostHeader from "./host/HostHeader";
import HostSidebar from "./host/HostSidebar";
import RequiresPlugins from "./host/RequiresPlugins";
import { HOST_VIEW_COMPONENTS, loadFiles, prepareView } from "./host/plugins/registry";
import { type HostView as View, type HostViewKey, findView, lookOnlyRefuses, viewPlugins } from "./host/views";
import Trans from "@/i18n/Trans";
import { useT, withTexts } from "@/i18n";
import { lazyPart, withoutSpinner } from "@/components/lazyPart";

const StartCommand = withoutSpinner(lazyPart(withTexts(() => import("./host/StartCommand"), "host")));

const LookOnlyNote = withoutSpinner(lazyPart(withTexts(() => import("./host/lookonly/LookOnlyNote"), "host")));
const RefusedView = lazyPart(withTexts(() => import("./host/lookonly/RefusedView"), "host", "lookOnly"));

// How soon the page notices that a host went away without a word.
const HOST_POLL_MS = 15_000;

interface Props {
    projectID: string;
    hostID: string;
    // The last segment of the URL.
    view: string;
    // Beside another host, whose menu is for both.
    bare?: boolean;
}

// HostView is the page of one host: its views in the sidebar (a disclosure
// on a phone), its heading, and the view.
export default function HostView({ projectID, hostID, view: segment, bare }: Props) {
    const t = useT();
    const project = useCurrentProject();
    const mine = useAccess(project.id);
    const hostQuery = useQuery({
        queryKey: qk.host(projectID, hostID),
        queryFn: () => getHost(projectID, hostID),
        refetchInterval: HOST_POLL_MS,
    });
    const host = hostQuery.data;
    const access = useMemo(() => accessOnHost(mine, host), [mine, host]);
    const { sessions, sysInfo } = useHostData(projectID, hostID, !!host && hostOnline(host));

    const liveSessions = sessions.filter((s) => !s.disconnected_at).length;
    const live = !!host?.agent_id && hostOnline(host);
    const { installed, reports, preparation, preparing } = useHostPlugins(projectID, live ? host : undefined, access);
    const { view, moved, source } = findView(segment);
    const scroll = useScrollPerView(segment);
    useEffect(() => prepareView(segment), [segment]);

    if (!host) {
        return <StateView state="loading" what={t("host:this")} error={hostQuery.error} onRetry={hostQuery.refetch} />;
    }
    if (view && moved) return <Moved to={hostHref(project.slug, hostID, view.key)} source={source} />;

    const os = host.os ?? "";
    const pending = hostPending(host);
    const shown = view && viewPlugins(view, os) ? view : undefined;
    const sidebar = (
        <HostSidebar
            host={host}
            access={access}
            active={shown}
            href={(key) => hostHref(project.slug, hostID, key)}
            installed={installed}
            preparing={preparing}
            reports={reports}
            liveSessions={live ? liveSessions : 0}
            findings={host.security_severity_counts}
            pending={pending}
        />
    );

    return (
        <HostContextProvider
            value={{
                host,
                hostID,
                access,
                live,
                installed,
                preparing: isNew(preparation),
                sysInfo: sysInfo.data ?? null,
                sysInfoError: sysInfo.error,
                sysInfoAt: sysInfo.dataUpdatedAt,
                refreshSysInfo: () => void sysInfo.refetch(),
            }}
        >
            {live && <LoadLater load={loadFiles} />}
            <div className="flex min-h-0 flex-1">
                <SideColumn none={bare}>{sidebar}</SideColumn>
                <div {...scroll} className="@container flex min-w-0 flex-1 flex-col overflow-auto">
                    {/* The margins are not the scroller's padding: a table's
                        header would stick below that. */}
                    <div className="flex shrink-0 grow flex-col gap-7 px-4 pt-7 pb-12 md:px-8">
                        <div className="md:hidden">
                            {/* The key closes it once a view is chosen. */}
                            <Disclosure
                                key={segment}
                                arrow="end"
                                summary={
                                    <>
                                        <span className="font-medium">{shown?.title ?? t("host:page.views")}</span>
                                        <span className="ml-auto text-text-muted">{t("host:page.allViews")}</span>
                                    </>
                                }
                            >
                                {sidebar}
                            </Disclosure>
                        </div>
                        <Banner host={host} live={live} canDecide={access.can("hosts:manage")} />
                        <HostHeader host={host} access={access} live={live} view={shown} />
                        {preparation && <Prepared host={host} p={preparation} access={mine} />}
                        {shown ? (
                            <Shown view={shown} host={host} pending={pending} href={hostHref(project.slug, hostID)} />
                        ) : (
                            <NoSuchView segment={segment} view={view} href={hostHref(project.slug, hostID)} />
                        )}
                    </div>
                </div>
            </div>
        </HostContextProvider>
    );
}

// Shown is the view, or why the host has nothing for it.
function Shown({ view, host, pending, href }: { view: View; host: Host; pending: boolean; href: string }) {
    const t = useT();
    if (lookOnlyRefuses(view, host)) {
        return (
            <Suspense fallback={<StateView state="loading" />}>
                <RefusedView view={view} os={host.os} href={href} />
            </Suspense>
        );
    }
    if (pending && view.key !== "info") {
        return <StateView state="empty" title={t("host:page.nothingYet")} description={t("host:page.approveFirst")} />;
    }
    return (
        <>
            {host.look_only && view.key === "info" && <LookOnlyNote host={host} />}
            <Views active={view} host={host} projectID={host.project_id} />
        </>
    );
}

// Moved leads an old address of a view to the new one. Of the list of
// sessions only the search goes on: the timeline has no other filter of it.
function Moved({ to, source }: { to: string; source?: string }) {
    const [params] = useSearchParams();
    if (!source) return <Redirect to={to} />;
    const next = new URLSearchParams(source === "changes" ? params : [["q", params.get("q") ?? ""]].filter(([, q]) => q));
    next.set("source", source);
    return <Goto to={`${to}?${next}`} />;
}

// SideColumn is the column of the views, where there is room for it.
function SideColumn({ none, children }: { none?: boolean; children: ReactNode }) {
    if (none) return null;
    return <aside className="w-58 shrink-0 overflow-y-auto border-r border-border bg-rail pt-5 pr-4 pb-8 pl-6 max-md:hidden">{children}</aside>;
}

// useScrollPerView keeps where each view was scrolled to: they share one
// scrolling column.
function useScrollPerView(view: string) {
    const ref = useRef<HTMLDivElement>(null);
    const at = useRef<Record<string, number>>({});
    useLayoutEffect(() => {
        if (ref.current) ref.current.scrollTop = at.current[view] ?? 0;
    }, [view]);
    return {
        ref,
        onScroll: (e: React.UIEvent<HTMLDivElement>) => {
            if (e.target === e.currentTarget) at.current[view] = e.currentTarget.scrollTop;
        },
    };
}

// Prepared is how far a host is that gets its plugins.
function Prepared({ host, p, access }: { host: Host; p: Preparation; access: Access }) {
    const phase = usePhase(p);
    const showLog = useTerminals((s) => s.showLog);
    useGoOn(p, host);
    if (!phase) return null;
    return <PrepareBar projectID={host.project_id} hostID={host.id} p={p} phase={phase} access={access} onLog={() => showLog({ host: logHost(host) })} />;
}

// useHostPlugins are the plugins of an online host, as far as the caller may see them. Without
// the permission to list them nothing is marked, and a view that lacks one says so when it
// asks the host. While they are being installed, those that came since are among them.
function useHostPlugins(projectID: string, host: Host | undefined, { can }: Access) {
    const agentID = host?.agent_id ?? "";
    const { ids } = useInstalledPluginIDs(projectID, can("plugins:read") ? agentID : "");
    const bare = ids?.size === 0;
    const { data } = usePreparation(host, bare);
    const preparation = host && data;
    const awaited = useAwaited(bare && (preparation?.state ?? "none") === "none");
    const { data: reports = [] } = usePluginReports(projectID, can("rpc:invoke") ? agentID : "");
    const installed = useMemo(() => ids && new Set([...ids, ...(preparation ? installedSoFar(preparation) : [])]), [ids, preparation]);
    // Until it is read the row of the host says it.
    const preparing = awaited || (preparation ?? host?.preparing)?.state === "running";
    return { installed, reports, preparation, preparing };
}

// useHostData is what the views share.
function useHostData(projectID: string, hostID: string, online: boolean) {
    const sessions = useQuery({
        queryKey: qk.hostSessions(projectID, hostID),
        queryFn: () => listHostSessions(projectID, hostID),
        refetchInterval: HOST_POLL_MS,
    });
    const sysInfo = useQuery({
        queryKey: qk.hostSysInfo(projectID, hostID),
        queryFn: () => getHostSysInfo(projectID, hostID),
        enabled: online,
    });
    return { sessions: sessions.data ?? [], sysInfo };
}

// Banner says what is unusual about the host: it waits for approval, two
// agents compete for it, it may be another host installed again, or it is away and the page shows what it last
// reported.
export function Banner({ host, live, canDecide }: { host: Host; live: boolean; canDecide: boolean }) {
    const { approveMu, rejectMu } = useApprovalMutations(host.project_id);
    if (hostPending(host)) {
        return (
            <Alert
                icon={
                    <span className="flex h-5 items-center">
                        <StatusDot tone="warning" />
                    </span>
                }
                className="border-border-strong"
                action={
                    canDecide && (
                        <div className="flex gap-2">
                            <ApproveButton
                                host={host}
                                disabled={rejectMu.isPending}
                                approving={approveMu.isPending}
                                opensReplaced
                                onApprove={() => approveMu.mutate({ hid: host.id, reason: "" })}
                            />
                            <RejectButton
                                host={host}
                                disabled={approveMu.isPending}
                                rejecting={rejectMu.isPending}
                                onReject={() => rejectMu.mutateAsync({ hid: host.id, reason: "" })}
                            />
                        </div>
                    )
                }
            >
                <Trans
                    k={canDecide ? "host:banner.pendingYours" : "host:banner.pending"}
                    parts={{ strong: <strong className="font-medium text-text-primary" /> }}
                />
                <PendingConflict host={host} className="mt-1" />
            </Alert>
        );
    }
    const notes = (
        <>
            {host.duplicate_agent && <DuplicateAgent />}
            {host.conflict_host_id && <Reinstalled host={host} canDecide={canDecide} />}
        </>
    );
    if (live) return notes;
    if (host.archived_at) {
        return (
            <Alert className="border-border-strong">
                <Trans
                    k="host:banner.archived"
                    parts={{
                        strong: <strong className="font-medium text-text-primary" />,
                        time: <RelativeTime value={host.archived_at} />,
                    }}
                />
            </Alert>
        );
    }
    return (
        <>
            {notes}
            <Stopped host={host} />
            <StateView state="offline" lastSeen={host.last_seen_at} dataFrom={clockTime(host.last_seen_at)} />
        </>
    );
}

// A host that was seen this long after it was stopped has been started again.
const STOP_TAKES_MS = 60_000;

// Stopped says how the agent starts again, if it was stopped from here.
function Stopped({ host }: { host: Host }) {
    const t = useT();
    const access = useAccess(host.project_id);
    const query = { action: ["host.stop"], targetId: host.id, outcome: "success" as const, limit: 1 };
    const { data } = useQuery({
        queryKey: qk.activities(host.project_id, query),
        queryFn: () => listProjectActivities(host.project_id, query),
        enabled: access.can("activity:read"),
    });
    const stop = data?.items[0];
    const meta = stop?.meta;
    if (!stop || !meta || typeof meta === "string" || typeof meta.start_command !== "string") return null;
    if (Date.parse(host.last_seen_at) > Date.parse(stop.at) + STOP_TAKES_MS) return null;
    const stopped = { start_command: meta.start_command, run_as: typeof meta.run_as === "string" ? meta.run_as : undefined };
    return (
        <Alert title={t("host:stop.isStopped")} className="border-border-strong">
            <StartCommand stopped={stopped} windows={host.os === "windows"} />
        </Alert>
    );
}

function DuplicateAgent() {
    const t = useT();
    return (
        <Alert tone="warning" title={t("host:banner.duplicate.title")}>
            <Trans k="host:banner.duplicate.what" parts={{ code: <code className="font-mono text-xs" /> }} />
        </Alert>
    );
}

function NoSuchView({ segment, view, href }: { segment: string; view?: View; href: string }) {
    const t = useT();
    return (
        <StateView
            state="empty"
            title={view ? t("host:noView.title", { view: view.title }) : t("host:noView.unknown")}
            description={view ? t("host:noView.why") : t("host:noView.unknownWhy", { segment })}
            action={
                <Button asChild size="sm" variant="outline">
                    <Link to={href}>{t("host:noView.goToInfo")}</Link>
                </Button>
            }
        />
    );
}

// Views renders the open view. The ones opened before stay mounted, so a
// directory or a search is still there on the way back.
function Views({ active, host, projectID }: { active: View; host: Host; projectID: string }) {
    const t = useT();
    const [opened, setOpened] = useState<readonly View[]>([active]);
    if (!opened.includes(active)) setOpened([...opened, active]);
    const agentID = host.agent_id ?? "";
    const os = host.os ?? "";
    const body = (view: View): ReactNode => {
        const Component = HOST_VIEW_COMPONENTS[view.key as HostViewKey];
        return (
            <RequiresPlugins projectID={projectID} agentID={agentID} view={view}>
                <Suspense fallback={<StateView state="loading" />}>
                    <Component
                        projectID={projectID}
                        hostID={host.id}
                        agentID={agentID}
                        hostOS={os}
                        pluginID={viewPlugins(view, os)?.[0] ?? ""}
                        active={view === active}
                    />
                </Suspense>
            </RequiresPlugins>
        );
    };
    return opened.map((view) => (
        <section
            key={view.key}
            aria-label={t("host:page.viewOf", { view: view.title, host: hostName(host) })}
            data-testid={`host-view-body-${view.key}`}
            hidden={view !== active}
            className={cn(
                "max-w-286",
                // The file browser fills what is left of the page and
                // scrolls inside.
                view === active && view.key === "files" && "flex min-h-105 max-w-none grow basis-0 flex-col",
            )}
        >
            {body(view)}
        </section>
    ));
}
