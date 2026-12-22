import {
    useCallback,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
} from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Archive, TerminalSquare } from "lucide-react";
import { useNavigate, useParams } from "react-router-dom";

import RefreshButton from "../components/RefreshButton";
import { useCurrentProject } from "../layout/ProjectShell";
import { space } from "../layout/theme";
import {
    Host,
    HostSysInfo,
    SessionRow,
    archiveHost,
    getHost,
    getHostSysInfo,
    listHostSessions,
} from "../lib/api";
import { toast } from "sonner";
import { humanizeError } from "../lib/humanizeError";
import { NotifyEvent, SessionEventPayload, onNotify } from "../lib/notify";
import { qk } from "../lib/queryKeys";
import { useGlobalTerminal } from "../terminal/GlobalTerminalContext";
import { ShellPickerButton } from "@/terminal/ShellMenu";

import { computeScrollSwap } from "./host/scrollPreservation";
import ActivityBar, { ACTIVITIES, Activity } from "./host/ActivityBar";
import {
    entryActivityKey,
    parsePluginActivity,
    visiblePluginEntries,
    type PluginUIEntry,
} from "./host/plugins/registry";
import BottomPanel, { BottomTab } from "./host/BottomPanel";
import HostLogsView from "./host/logs/HostLogsView";
import HostHeaderBar from "./host/HostHeaderBar";
import { HostContextProvider } from "./host/HostContext";
import ProcessesTab from "./host/ProcessesTab";

import {
    useInstalledPluginIDs,
    useNewPluginActivities,
} from "../lib/activityPlugins";
import PluginsTab from "./host/PluginsTab";

import { Button } from "@/components/ui/button";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import { hostLastSeen, hostOnline, hostPending } from "@/lib/time";
import { belowAdmin, useProjectRole } from "@/lib/useProjectRole";

interface Props {
    projectID: string;
    hostID: string;
}

// HostView is the right-pane VSCode-style layout for a selected host.
// Anatomy:
//   · HostHeaderBar — back link + identity pills + actions
//   · ActivityBar (44 px) — vertical icons for the 6 activities
//   · ActivityPane     — renders the active activity body
//   · BottomPanel (collapsible) — Processes for "peek while editing";
//     defaults collapsed.
//
// URL-driven activity selection so deep links (`/hosts/<id>/files`)
// keep working — the slugs match the legacy tab keys (files / info /
// sessions / processes / security) so existing bookmarks resolve.

export default function HostView({ projectID, hostID }: Props) {
    const queryClient = useQueryClient();
    const hostQuery = useQuery({
        queryKey: qk.host(projectID, hostID),
        queryFn: () => getHost(projectID, hostID),
    });
    const sessionsQuery = useQuery({
        queryKey: qk.hostSessions(projectID, hostID),
        queryFn: () => listHostSessions(projectID, hostID),
    });
    const sysInfoQuery = useQuery({
        queryKey: qk.hostSysInfo(projectID, hostID),
        queryFn: () => getHostSysInfo(projectID, hostID),
    });

    const host: Host | null = hostQuery.data ?? null;
    const agentID = host?.agent_id ?? "";
    const hostOS = host?.os ?? "";
    // Per-tab plugin gating. Reads the agent's installed-plugins list
    // once; ActivityBar's PluginActivityButton handles dimming via
    // entryReady, and RequiresPlugins inside each tab body uses the
    // same cache for the install guide. Same query-key as PluginsTab
    // so an install there refreshes here without an explicit refetch.
    const installedPlugins = useInstalledPluginIDs(projectID, agentID);

    // Plugin-shipped activity entries from PLUGIN_UI_REGISTRY,
    // filtered by what's installed AND the host's runtime.GOOS.
    // Empty until the installed-plugins query resolves; the
    // ActivityBar handles `[]` cleanly (no divider, no extra icons).
    const pluginEntries: ReadonlyArray<PluginUIEntry> = useMemo(
        () => visiblePluginEntries(installedPlugins.ids ?? null, hostOS),
        [installedPlugins.ids, hostOS],
    );
    // "New" indicator state — VS-Code-style dot on freshly-installed
    // plugin icons until the operator clicks them. Persisted per host
    // in localStorage; first-encounter bootstrap seeds with whatever
    // is currently installed so existing plugins don't all show "new"
    // on first page load after the upgrade.
    const { newPluginIDs, markSeen } = useNewPluginActivities(
        projectID,
        agentID,
        installedPlugins.ids ?? null,
    );
    // useMemo so the identity is stable across renders: this feeds
    // effect and memo dependency arrays below, and `?? []` alone
    // hands them a fresh array every time, which defeats the
    // memoisation entirely and re-runs the effects on every render.
    const sessions: SessionRow[] = useMemo(
        () => sessionsQuery.data ?? [],
        [sessionsQuery.data],
    );
    const sysInfo: HostSysInfo | null = sysInfoQuery.data ?? null;
    const sysInfoError: string | null = sysInfoQuery.error
        ? humanizeError(sysInfoQuery.error)
        : null;
    const sysInfoLoading = sysInfoQuery.isFetching;
    const loading = hostQuery.isFetching || sessionsQuery.isFetching;

    // pickedSessionID drives which session Terminal / Files operate
    // on. Despite the name, the value is the host's agent_id, not the
    // sessions-row UUID — every per-host RPC route on the server
    // (/api/v1/agents/:id/fs, /terminal/:id/ws, /rpc/:id, …) keys off
    // the agent_id from the cert SAN, which is what core.AgentLinkService
    // is registered under. Using the sessions-row id here would 404
    // because that's a fresh UUID per insert with no relationship to
    // the cert. The "session" framing stays in the variable name so
    // existing tab props keep working without churn.
    //
    // Derived during render, not held in state. It used to be state
    // written by an effect that recomputed it from these same two
    // values and nothing else — so every sessions update cost a
    // second render pass to converge, and a reader had to go check
    // whether anything else ever wrote it. Nothing did.
    const pickedSessionID = useMemo(() => {
        const live = sessions.filter((sess) => !sess.disconnected_at);
        return live.length > 0 && host?.agent_id ? host.agent_id : null;
    }, [sessions, host?.agent_id]);

    const project = useCurrentProject();
    const role = useProjectRole(project.id);
    const navigate = useNavigate();
    const { openShell } = useGlobalTerminal();
    const { tab: tabParam } = useParams<{ tab?: string }>();
    // Activity = either a hardcoded first-party slug OR a registry
    // entry's activityKey (which is usually `plugin:<plugin_id>` but
    // can be a stable override like "files" for tabs migrated out of
    // the first-party set in Q2).
    const tabIsKnown =
        (ACTIVITIES as readonly string[]).includes(tabParam ?? "") ||
        pluginEntries.some((e) => entryActivityKey(e) === (tabParam ?? ""));
    const activeActivity: Activity = tabIsKnown
        ? (tabParam as Activity)
        : "files";
    const setActiveActivity = (key: Activity) => {
        // Clicking a plugin activity icon clears its "new" dot.
        // No-op for first-party activities (the parser returns null,
        // and markSeen is idempotent on unknown ids anyway).
        const parsed = parsePluginActivity(key);
        if (parsed) markSeen(parsed.pluginID);
        void navigate(`/projects/${project.slug}/hosts/${hostID}/${key}`);
    };

    // BottomPanel state (open/collapsed, active tab, height) lives
    // here rather than inside BottomPanel because we want it sticky
    // across activity switches. localStorage persistence is intentionally
    // out-of-scope for v1 — operators who keep the panel open can re-
    // expand on next load (one click).
    const [bottomOpen, setBottomOpen] = useState(false);
    const [bottomTab, setBottomTab] = useState<BottomTab>("processes");
    const [bottomHeight, setBottomHeight] = useState(220);

    // Declared up here, above the loading/not-found guards below, so
    // the hook count is the same on every render — see PluginsTab for
    // what happens when a guard sneaks above a hook.
    const [archiveOpen, setArchiveOpen] = useState(false);
    async function archive() {
        await archiveHost(project.id, hostID, "");
        toast.success("Host archived");
        void queryClient.invalidateQueries({ queryKey: qk.hosts(project.id) });
        void queryClient.invalidateQueries({ queryKey: qk.archivedHosts(project.id) });
        void queryClient.invalidateQueries({ queryKey: qk.pendingHosts(project.id) });
        void queryClient.invalidateQueries({ queryKey: qk.pendingHostsCount(project.id) });
        void navigate(`/projects/${project.slug}/hosts`);
    }

    // Per-activity scroll preservation. Each activity panel shares one
    // scroll container; without help every switch resets scrollTop to
    // 0. computeScrollSwap is the pure brain.
    const scrollRef = useRef<HTMLDivElement | null>(null);
    const scrollMapRef = useRef(new Map<string, number>());
    const prevTabRef = useRef<string | null>(null);
    useLayoutEffect(() => {
        const el = scrollRef.current;
        if (!el) {
            prevTabRef.current = activeActivity;
            return;
        }
        const result = computeScrollSwap(
            scrollMapRef.current,
            prevTabRef.current,
            el.scrollTop,
            activeActivity,
        );
        scrollMapRef.current = result.map;
        el.scrollTop = result.scrollTop;
        prevTabRef.current = activeActivity;
    }, [activeActivity]);

    const refresh = useCallback(() => {
        void queryClient.invalidateQueries({ queryKey: qk.host(projectID, hostID) });
        void queryClient.invalidateQueries({ queryKey: qk.hostSessions(projectID, hostID) });
        void queryClient.invalidateQueries({ queryKey: qk.hostSysInfo(projectID, hostID) });
    }, [queryClient, projectID, hostID]);

    const refreshSysInfo = useCallback(() => {
        void queryClient.invalidateQueries({ queryKey: qk.hostSysInfo(projectID, hostID) });
    }, [queryClient, projectID, hostID]);

    const refetchSessions = useCallback(() => {
        void queryClient.invalidateQueries({ queryKey: qk.hostSessions(projectID, hostID) });
    }, [queryClient, projectID, hostID]);

    useEffect(() => {
        const matches = (p: SessionEventPayload) =>
            p?.host_id === hostID && p?.project_id === projectID;
        const offs: Array<() => void> = [];
        offs.push(
            onNotify(NotifyEvent.SessionOpened, (data) => {
                if (matches(data as SessionEventPayload)) refetchSessions();
            }),
        );
        offs.push(
            onNotify(NotifyEvent.SessionClosed, (data) => {
                if (matches(data as SessionEventPayload)) refetchSessions();
            }),
        );
        return () => offs.forEach((off) => off());
    }, [projectID, hostID, refetchSessions]);

    if (!host) {
        return (
            <StateView
                state="loading"
                what="the host"
                error={hostQuery.error}
                onRetry={hostQuery.refetch}
            />
        );
    }

    const primary =
        host.primary_alias || host.hostname || host.machine_id?.slice(0, 8) || "unknown";
    const offline = !hostPending(host) && !hostOnline(host);
    const liveSessions = sessions.filter((s) => !s.disconnected_at);
    const liveCount = liveSessions.length;
    // shell undefined opens the host's remembered shell (#500).
    const openHostShell = (shell?: string) => {
        if (!host.agent_id) return;
        openShell({
            projectID: project.id,
            projectSlug: project.slug,
            hostId: hostID,
            sessionHash: host.agent_id,
            label: primary,
            shell,
        });
    };

    return (
        <div style={{ display: "flex", flexDirection: "column", height: "100%", minHeight: 0 }}>
            <HostHeaderBar project={project} host={host} actions={
                <HostActions
                    os={host.os}
                    hostID={hostID}
                    role={role}
                    live={liveCount > 0 && !!host.agent_id}
                    loading={loading}
                    onOpenShell={openHostShell}
                    onArchive={() => setArchiveOpen(true)}
                    onRefresh={refresh}
                />
            } />
            <ConfirmDialog
                open={archiveOpen}
                onOpenChange={setArchiveOpen}
                title={`Archive ${primary}?`}
                description="It drops out of the fleet list and the approval queue. Its terminal recordings, security scans and config audits are kept, and you can restore it from Hosts → Archived. If the agent reconnects, the host comes back on its own."
                confirmLabel="Archive"
                onConfirm={archive}
            />
            <div style={{ flex: 1, minHeight: 0, display: "flex" }}>
                <ActivityBar
                    active={activeActivity}
                    onSelect={setActiveActivity}
                    badges={{ sessions: sessions.length || undefined }}
                    pluginEntries={pluginEntries}
                    newPluginIDs={newPluginIDs}
                    installedPluginIDs={installedPlugins.ids ?? undefined}
                />
                <HostContextProvider
                    value={{
                        host,
                        hostID,
                        sessions,
                        pickedSessionID,
                        sysInfo,
                        sysInfoError,
                        sysInfoLoading,
                        refreshSysInfo,
                    }}
                >
                    <div
                        style={{
                            flex: 1,
                            minWidth: 0,
                            minHeight: 0,
                            display: "flex",
                            flexDirection: "column",
                        }}
                    >
                        {offline && (
                            <div className="px-4 pt-4">
                                <StateView state="offline" lastSeen={hostLastSeen(host)} />
                            </div>
                        )}
                        <div
                            ref={scrollRef}
                            style={{
                                flex: 1,
                                minHeight: 0,
                                // Files manages its own internal scroll (file
                                // list and viewer scroll independently); the
                                // outer container must not race with the inner
                                // regions or the toggle/breadcrumb chrome
                                // would slide below the fold. Other activities
                                // are card stacks that need outer scroll.
                                overflow: activeActivity === "files" ? "hidden" : "auto",
                                display: "flex",
                                flexDirection: "column",
                            }}
                        >
                            {/* Q2-Q4 moved Files / Info / Sessions /
                                Processes / Security / Config into
                                PLUGIN_UI_REGISTRY. The pluginEntries.map
                                block below renders them via activityKey
                                lookup, with adapters reading host / sysInfo
                                / sessions / hostID from HostContextProvider.
                                Only the Plugins catalogue tab stays hardcoded
                                — it's the registry's manager itself. */}
                            <div
                                style={{
                                    display: activeActivity === "plugins" ? "block" : "none",
                                    padding: space[4],
                                }}
                            >
                                <PluginsTab
                                    projectID={projectID}
                                    hostID={hostID}
                                    agentID={agentID}
                                    hostOS={hostOS}
                                    active={activeActivity === "plugins"}
                                />
                            </div>
                            {/* Plugin-shipped activity bodies. Each
                                registry entry gets its own keyed-by-id
                                container so React preserves component
                                state when the operator switches between
                                sibling plugin tabs. */}
                            {pluginEntries.map((entry) => {
                                const isActive =
                                    activeActivity === entryActivityKey(entry);
                                const Component = entry.component;
                                // The Files tab needs special padding +
                                // flex sizing (the file browser is full-
                                // bleed); other tabs are card stacks that
                                // get the standard space[4] gutter. The
                                // Q2 migration kept this special-case so
                                // FilesActivity-as-plugin-entry visually
                                // matches the legacy hardcoded path.
                                const isFilesEntry =
                                    entryActivityKey(entry) === "files";
                                return (
                                    <div
                                        key={entry.pluginID}
                                        data-testid={`host-tab-body-${entry.pluginID}`}
                                        style={
                                            isFilesEntry
                                                ? {
                                                      display: isActive
                                                          ? "flex"
                                                          : "none",
                                                      flexDirection: "column",
                                                      flex: 1,
                                                      minHeight: 0,
                                                      padding: space[3],
                                                  }
                                                : {
                                                      display: isActive
                                                          ? "block"
                                                          : "none",
                                                      padding: space[4],
                                                  }
                                        }
                                    >
                                        <Component
                                            projectID={projectID}
                                            agentID={agentID}
                                            hostOS={hostOS}
                                            active={isActive}
                                        />
                                    </div>
                                );
                            })}
                        </div>
                        <BottomPanel
                            open={bottomOpen}
                            activeTab={bottomTab}
                            onActiveTabChange={setBottomTab}
                            onToggle={() => setBottomOpen((o) => !o)}
                            onClose={() => setBottomOpen(false)}
                            height={bottomHeight}
                            onHeightChange={setBottomHeight}
                        >
                            <BottomPanelBody
                                tab={bottomTab}
                                open={bottomOpen}
                                projectID={projectID}
                                hostID={hostID}
                                agentID={agentID}
                            />
                        </BottomPanel>
                    </div>
                </HostContextProvider>
            </div>
        </div>
    );
}

// BottomPanelBody renders the active bottom-panel tab. Only the active
// tab mounts, and it polls only while the panel is open.
function BottomPanelBody({
    tab,
    open,
    projectID,
    hostID,
    agentID,
}: {
    tab: BottomTab;
    open: boolean;
    projectID: string;
    hostID: string;
    agentID: string;
}) {
    return (
        <div style={{ padding: space[3] }}>
            {tab === "processes" ? (
                <ProcessesTab
                    projectID={projectID}
                    hostID={hostID}
                    agentID={agentID}
                    active={open}
                />
            ) : (
                <HostLogsView projectID={projectID} hostID={hostID} active={open} />
            )}
        </div>
    );
}

// HostActions are the buttons in the host header: those the caller's role
// reaches.
function HostActions({
    os,
    hostID,
    role,
    live,
    loading,
    onOpenShell,
    onArchive,
    onRefresh,
}: {
    os?: string;
    hostID: string;
    role: ReturnType<typeof useProjectRole>;
    // An agent session is connected.
    live: boolean;
    loading: boolean;
    onOpenShell: (shell?: string) => void;
    onArchive: () => void;
    onRefresh: () => void;
}) {
    const canOpenShell = live && role !== "viewer";
    return (
        <span style={{ display: "inline-flex", alignItems: "center", gap: space[2] }}>
            <span style={{ display: "inline-flex" }}>
                <Button
                    size="icon-sm"
                    variant="outline"
                    disabled={!canOpenShell}
                    onClick={() => onOpenShell()}
                    className="rounded-r-none"
                    aria-label="Open terminal"
                    title={
                        role === "viewer"
                            ? "You need the operator role to open a terminal"
                            : canOpenShell
                              ? "Open a shell in the bottom drawer"
                              : "No live agent session"
                    }
                >
                    <TerminalSquare className="size-3.5" />
                </Button>
                <ShellPickerButton
                    os={os}
                    hostId={hostID}
                    disabled={!canOpenShell}
                    onOpen={onOpenShell}
                />
            </span>
            {!belowAdmin(role) && (
                <Button
                    size="icon-sm"
                    variant="outline"
                    onClick={onArchive}
                    aria-label="Archive host"
                    title="Archive this host — removes it from the fleet list, keeps its history"
                >
                    <Archive className="size-3.5" />
                </Button>
)}
            <RefreshButton
                loading={loading}
                onClick={onRefresh}
                iconOnly
                aria-label="Refresh"
                title="Refresh host"
            />
        </span>
    );
}
