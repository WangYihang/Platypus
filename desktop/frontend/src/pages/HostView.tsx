import { type ReactNode, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import Disclosure from "@/components/Disclosure";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import StatusDot from "@/components/StatusDot";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import Redirect from "@/layout/Redirect";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref } from "@/layout/nav";
import { type Host, getHost, getHostSysInfo, listHostSessions } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useInstalledPluginIDs } from "@/lib/installedPlugins";
import { NotifyEvent, type SessionEventPayload, onNotify } from "@/lib/notify";
import { qk } from "@/lib/queryKeys";
import { hasRole } from "@/lib/roles";
import { clockTime, hostLastSeen, hostOnline, hostPending } from "@/lib/time";
import { useProjectRole } from "@/lib/useProjectRole";

import { ApproveButton, PendingConflict, RejectButton } from "./fleet/HostConflict";
import { useApprovalMutations } from "./fleet/useApprovalMutations";
import { HostContextProvider } from "./host/HostContext";
import HostHeader from "./host/HostHeader";
import HostSidebar from "./host/HostSidebar";
import RequiresPlugins from "./host/RequiresPlugins";
import { HOST_VIEW_COMPONENTS } from "./host/plugins/registry";
import { type HostView as View, type HostViewKey, findView, viewPlugins } from "./host/views";

// How soon the page notices that a host went away without a word.
const HOST_POLL_MS = 15_000;

interface Props {
    projectID: string;
    hostID: string;
    // The last segment of the URL.
    view: string;
}

// HostView is the page of one host: its views in the sidebar (a disclosure
// on a phone), its heading, and the view.
export default function HostView({ projectID, hostID, view: segment }: Props) {
    const project = useCurrentProject();
    const role = useProjectRole(project.id);
    const hostQuery = useQuery({
        queryKey: qk.host(projectID, hostID),
        queryFn: () => getHost(projectID, hostID),
        refetchInterval: HOST_POLL_MS,
    });
    const host = hostQuery.data;
    const { sessions, sysInfo, refresh, refreshing } = useHostData(projectID, hostID, !!host && hostOnline(host));

    const liveSessions = sessions.filter((s) => !s.disconnected_at).length;
    const live = !!host?.agent_id && hostOnline(host) && liveSessions > 0;
    // Only an admin may list the plugins. For others nothing is marked, and a
    // view that lacks one says so when it asks the host.
    const canList = live && hasRole(role, "admin");
    const { ids: installed } = useInstalledPluginIDs(projectID, canList ? (host?.agent_id ?? "") : "");
    const { view, moved } = findView(segment);
    const scroll = useScrollPerView(segment);

    if (!host) {
        return <StateView state="loading" what="the host" error={hostQuery.error} onRetry={hostQuery.refetch} />;
    }
    if (view && moved) return <Redirect to={hostHref(project.slug, hostID, view.key)} />;

    const os = host.os ?? "";
    const pending = hostPending(host);
    const shown = view && viewPlugins(view, os) ? view : undefined;
    const sidebar = (
        <HostSidebar
            os={os}
            active={shown}
            href={(key) => hostHref(project.slug, hostID, key)}
            installed={installed}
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
                role,
                live,
                installed,
                sessions,
                sysInfo: sysInfo.data ?? null,
                sysInfoError: sysInfo.error,
                sysInfoAt: sysInfo.dataUpdatedAt,
                refreshSysInfo: () => void sysInfo.refetch(),
            }}
        >
            <div className="flex min-h-0 flex-1">
                <aside className="w-58 shrink-0 overflow-y-auto border-r border-border bg-rail pt-5 pr-4 pb-8 pl-6 max-md:hidden">
                    {sidebar}
                </aside>
                <div {...scroll} className="flex min-w-0 flex-1 flex-col overflow-auto">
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
                                        <span className="font-medium">{shown?.title ?? "Views"}</span>
                                        <span className="ml-auto text-text-muted">All host views</span>
                                    </>
                                }
                            >
                                {sidebar}
                            </Disclosure>
                        </div>
                        <Banner host={host} live={live} canDecide={hasRole(role, "admin")} />
                        <HostHeader host={host} role={role} live={live} refreshing={refreshing} onRefresh={refresh} />
                        {!shown ? (
                            <NoSuchView segment={segment} view={view} href={hostHref(project.slug, hostID)} />
                        ) : pending && shown.key !== "info" ? (
                            <StateView state="empty" title="Nothing here yet" description="Approve the host first." />
                        ) : (
                            <Views active={shown} host={host} projectID={projectID} />
                        )}
                    </div>
                </div>
            </div>
        </HostContextProvider>
    );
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

// useHostData is what the views share, kept current by session events.
function useHostData(projectID: string, hostID: string, online: boolean) {
    const queryClient = useQueryClient();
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
    const reload = useCallback(() => {
        for (const queryKey of [
            qk.host(projectID, hostID),
            qk.hostSessions(projectID, hostID),
            qk.hostSysInfo(projectID, hostID),
            qk.hosts(projectID),
        ]) {
            void queryClient.invalidateQueries({ queryKey });
        }
    }, [queryClient, projectID, hostID]);
    useEffect(() => {
        const onSession = (data: unknown) => {
            const p = data as SessionEventPayload;
            if (p?.host_id === hostID && p.project_id === projectID) reload();
        };
        const off = [NotifyEvent.SessionOpened, NotifyEvent.SessionClosed].map((e) => onNotify(e, onSession));
        return () => off.forEach((f) => f());
    }, [projectID, hostID, reload]);
    return { sessions: sessions.data ?? [], sysInfo, refresh: reload, refreshing: sysInfo.isFetching };
}

// Banner says what is unusual about the host: it waits for approval, two
// agents compete for it, or it is away and the page shows what it last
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
                <strong className="font-medium text-text-primary">This host is waiting for approval.</strong> Its agent
                can’t open links until {canDecide ? "you approve" : "an admin approves"} it.
                <PendingConflict host={host} className="mt-1" />
            </Alert>
        );
    }
    if (host.duplicate_agent) {
        return (
            <Alert tone="warning" title="Two agents are running with this host’s identity">
                They keep cutting each other’s connection, which closes terminals and stops transfers. On the host,
                find them with <code className="font-mono text-xs">pgrep -af platypus-agent</code> and stop one. If this
                machine was copied from another, delete the agent’s data directory on the copy and enroll it again.
            </Alert>
        );
    }
    if (live) return null;
    if (host.archived_at) {
        return (
            <Alert className="border-border-strong">
                <strong className="font-medium text-text-primary">
                    Archived <RelativeTime value={host.archived_at} />.
                </strong>{" "}
                This page shows what the host last reported. You can restore it from Hosts, Archived.
            </Alert>
        );
    }
    return <StateView state="offline" lastSeen={hostLastSeen(host)} dataFrom={clockTime(host.last_seen_at)} />;
}

function NoSuchView({ segment, view, href }: { segment: string; view?: View; href: string }) {
    return (
        <StateView
            state="empty"
            title={view ? `${view.title} is not available on this host` : "No such view"}
            description={
                view ? "Its operating system does not have it." : `A host has no view called "${segment}".`
            }
            action={
                <Button asChild size="sm" variant="outline">
                    <Link to={href}>Go to Info</Link>
                </Button>
            }
        />
    );
}

// Views renders the open view. The ones opened before stay mounted, so a
// directory or a search is still there on the way back.
function Views({ active, host, projectID }: { active: View; host: Host; projectID: string }) {
    const [opened, setOpened] = useState<readonly View[]>([active]);
    if (!opened.includes(active)) setOpened([...opened, active]);
    const agentID = host.agent_id ?? "";
    const os = host.os ?? "";
    const body = (view: View): ReactNode => {
        const Component = HOST_VIEW_COMPONENTS[view.key as HostViewKey];
        return (
            <RequiresPlugins projectID={projectID} agentID={agentID} view={view}>
                <Component
                    projectID={projectID}
                    hostID={host.id}
                    agentID={agentID}
                    hostOS={os}
                    pluginID={viewPlugins(view, os)?.[0] ?? ""}
                    active={view === active}
                />
            </RequiresPlugins>
        );
    };
    return opened.map((view) => (
        <section
            key={view.key}
            aria-label={view.title}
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
