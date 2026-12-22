import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
    AlertTriangle,
    ArrowUpCircle,
    Download,
    History,
    Loader2,
    MoreHorizontal,
    Plus,
    ScrollText,
    Trash2,
    Upload,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

import EmptyState from "../../components/EmptyState";
import { font, palette, radius, space } from "../../layout/theme";
import { humanizeError } from "../../lib/humanizeError";
import {
    InstalledPlugin,
    PluginInstallBlock,
    enablePlugin,
    getPluginCompat,
    installFromSystem,
    listPlugins,
    uninstallPlugin,
} from "../../lib/api/agents/plugins";
import {
    SystemPlugin,
    listSystemPlugins,
} from "../../lib/api/system_plugins";

import PluginLogsDrawer from "./plugins/PluginLogsDrawer";
import PublisherBadge from "./plugins/PublisherBadge";
import UpgradePluginDialog, { usePluginLatest } from "./plugins/UpgradePluginDialog";
import InstallFromMarketplaceDialog from "./plugins/InstallFromMarketplaceDialog";
import InstallFromFilesDialog from "./plugins/InstallFromFilesDialog";
import { viewsNeedingPlugin } from "./plugins/registry";
import Mono from "@/components/Mono";

interface Props {
    projectID: string;
    /** Host row UUID — used for cache keys + react-query invalidation. */
    hostID: string;
    /**
     * The host's agent_id (cert SAN). All `/agents/:agent_id/...`
     * endpoints key on this, NOT on the host row UUID. Empty string
     * when the host record exists but the agent has never enrolled
     * (e.g. fingerprint-only fallback rows); the tab renders an
     * empty-state in that case rather than firing a guaranteed-404.
     */
    agentID: string;
    /**
     * Agent's reported runtime.GOOS ("linux", "darwin", "windows", "").
     * Used by the Available section to hide system plugins whose
     * manifest os_targets doesn't include this OS — e.g. a linux
     * agent shouldn't see sys-procs-darwin in its installable list.
     * Empty string ≡ "OS unknown" → don't filter (show everything).
     */
    hostOS: string;
    active: boolean;
}

// PluginsTab is the per-host plugin management surface. It lists what
// the agent reports as installed, lets the operator toggle each one
// enabled/disabled, uninstall (with optional state purge), and tail
// the plugin's forwarded logs (served from the server, #418).
//
// Install-from-marketplace lives in a sibling iteration; that flow
// reuses the CapabilityConfirmDialog from components/ and posts to
// the same `/plugins` endpoint this tab reads from.
export default function PluginsTab({
    projectID,
    hostID,
    agentID,
    hostOS,
    active,
}: Props) {
    const queryClient = useQueryClient();

    // Cache key is shared with `useInstalledPluginIDs`
    // (lib/activityPlugins.ts) and `<RequiresPlugins>`. Keying on
    // agentID (the cert-SAN identifier the API actually uses)
    // means install / uninstall mutations here invalidate the
    // activity-bar's "which plugins are installed" view AND the
    // per-tab install-guard, so a fresh install reactively
    // surfaces the new sidebar icon without a page refresh.
    //
    // Earlier this was keyed on hostID (the host row UUID) which
    // diverged from the `useInstalledPluginIDs(agentID)` consumer
    // — installs left the activity bar stale.
    const queryKey = ["agent-plugins", projectID, agentID] as const;

    const plugins = useQuery({
        queryKey,
        queryFn: () => listPlugins(projectID, agentID),
        // Don't fire when we don't have an agent_id yet — would always
        // 404 ("agent not connected") and the empty-state below covers
        // the "host exists but agent never enrolled" case more cleanly.
        enabled: active && agentID !== "",
        // Plugins state changes only on operator action; no need to
        // poll. Mutations invalidate this key.
        refetchOnWindowFocus: false,
        retry: false,
    });

    // System catalog — server-wide list of every system-eligible
    // plugin staged on this server. Used to render the Available
    // section (everything not yet installed on this host). Server-
    // wide so the cache is shared across hosts; per-host filtering
    // is purely client-side.
    const systemCatalog = useQuery({
        queryKey: ["system-plugins"] as const,
        queryFn: () => listSystemPlugins(),
        enabled: active,
        refetchOnWindowFocus: false,
        retry: false,
    });

    // Plugin versions the server holds back from this agent because
    // the agent is too old to run them (#406). Read from the DB, so
    // it shows while the agent is offline too. Best-effort: a failure
    // here just hides the notices.
    const compatKey = ["agent-plugin-compat", projectID, agentID] as const;
    const compat = useQuery({
        queryKey: compatKey,
        queryFn: () => getPluginCompat(projectID, agentID),
        enabled: active && agentID !== "",
        refetchOnWindowFocus: false,
        retry: false,
    });

    const enable = useMutation({
        mutationFn: (vars: { id: string; enabled: boolean }) =>
            enablePlugin(projectID, agentID, vars.id, vars.enabled),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey });
        },
        onError: (err) => toast.error(humanizeError(err)),
    });

    const [confirming, setConfirming] = useState<InstalledPlugin | null>(null);
    const [purgeState, setPurgeState] = useState(false);

    const uninstall = useMutation({
        mutationFn: (vars: { id: string; purgeState: boolean }) =>
            uninstallPlugin(projectID, agentID, vars.id, { purgeState: vars.purgeState }),
        onSuccess: () => {
            toast.success("Plugin uninstalled");
            setConfirming(null);
            setPurgeState(false);
            void queryClient.invalidateQueries({ queryKey });
        },
        onError: (err) => toast.error(humanizeError(err)),
    });

    const [logsTarget, setLogsTarget] = useState<InstalledPlugin | null>(null);
    const [upgrading, setUpgrading] = useState<InstalledPlugin | null>(null);
    // Newest marketplace version per installed plugin (#475).
    const latestOf = usePluginLatest(projectID, active && agentID !== "");
    const [installerOpen, setInstallerOpen] = useState(false);
    const [filesInstallerOpen, setFilesInstallerOpen] = useState(false);

    // installFromSystem mutation — separate from the marketplace
    // install path because the trust source (system publisher key)
    // and the artefact store (server-side bundle) are distinct.
    const installSystem = useMutation({
        mutationFn: (vars: { p: SystemPlugin }) =>
            installFromSystem(projectID, agentID, {
                pluginID: vars.p.id,
                version: vars.p.version,
                // Grant the FULL declared capability set the manifest
                // requested. System plugins are server-trusted so we
                // don't make the operator pick a subset here; if they
                // want a narrower grant they can install a custom
                // build of the same plugin via the marketplace path.
                grantedCapabilities: vars.p.capabilities ?? [],
            }),
        onSuccess: (_res, vars) => {
            toast.success(`Installed ${vars.p.name}`);
            void queryClient.invalidateQueries({ queryKey });
            void queryClient.invalidateQueries({ queryKey: compatKey });
        },
        onError: (err) => toast.error(humanizeError(err)),
    });

    // Memoised derivations — declared BEFORE the early-return guards
    // below so React's rules-of-hooks invariant holds across the
    // loading→loaded transition (every render must call the same
    // hooks in the same order).
    // useMemo so the identity is stable across renders: this feeds
    // effect and memo dependency arrays below, and `?? []` alone
    // hands them a fresh array every time, which defeats the
    // memoisation entirely and re-runs the effects on every render.
    const list = useMemo(() => plugins.data ?? [], [plugins.data]);
    const installedIDs = useMemo(
        () => new Set(list.map((p) => p.id)),
        [list],
    );
    const blocks = useMemo(
        () => compat.data?.blocks ?? [],
        [compat.data],
    );
    const blockByID = useMemo(
        () => new Map(blocks.map((b) => [b.plugin_id, b])),
        [blocks],
    );
    // Held back and not installed at all: no row to attach to above.
    const heldBackOnly = useMemo(
        () => blocks.filter((b) => !installedIDs.has(b.plugin_id)),
        [blocks, installedIDs],
    );
    // Available = system catalog minus installed minus OS-mismatched.
    // os_targets empty / undefined ≡ "applies everywhere" → always
    // shown. host.os empty ≡ "OS unknown" → don't filter (better to
    // show too much than to silently hide everything for a freshly-
    // enrolled agent that hasn't reported sysinfo yet).
    const available = useMemo<SystemPlugin[]>(() => {
        const catalog = systemCatalog.data ?? [];
        return catalog.filter((p) => {
            if (installedIDs.has(p.id)) return false;
            if (
                hostOS &&
                p.os_targets &&
                p.os_targets.length > 0 &&
                !p.os_targets.includes(hostOS)
            ) {
                return false;
            }
            return true;
        });
    }, [systemCatalog.data, installedIDs, hostOS]);

    // Every guard lives here, below the last hook. The
    // agent-not-enrolled check used to sit up next to the queries,
    // above seven other hooks — so the render that saw agentID become
    // non-empty called seven more hooks than the one before it, which
    // is the "Rendered more hooks than during the previous render"
    // crash. The queries already decline to fire via their `enabled`
    // predicate, so nothing is fetched while we are in this state.
    if (agentID === "") {
        return (
            <EmptyState
                title="Agent not enrolled"
                description="This host record exists but no agent has connected yet. Plugins can be managed once the agent has connected."
            />
        );
    }

    if (plugins.isLoading) {
        return (
            <div style={{ display: "flex", justifyContent: "center", padding: space[6] }}>
                <Loader2 className="size-5 animate-spin" />
            </div>
        );
    }

    if (plugins.error) {
        return (
            <EmptyState
                title="Couldn't load plugins"
                description={humanizeError(plugins.error)}
            />
        );
    }

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <div style={{ display: "flex", justifyContent: "flex-end", gap: space[2] }}>
                <Button size="sm" variant="outline" onClick={() => setFilesInstallerOpen(true)}>
                    <Upload className="size-3.5" />
                    Install from files
                </Button>
                <Button size="sm" onClick={() => setInstallerOpen(true)}>
                    <Plus className="size-3.5" />
                    Install from Marketplace
                </Button>
            </div>
            {list.length === 0 ? (
                <EmptyState
                    title="No plugins installed"
                    description="Install plugins from the marketplace, or from files you built and signed, to give this agent capabilities."
                />
            ) : (
                <section>
                    <SectionHeading>
                        Installed ({list.length})
                    </SectionHeading>
                    <ul
                        style={{
                            listStyle: "none",
                            padding: 0,
                            margin: 0,
                            display: "flex",
                            flexDirection: "column",
                            gap: space[2],
                        }}
                    >
                        {list.map((p) => (
                            <PluginRow
                                key={p.id}
                                plugin={p}
                                block={blockByID.get(p.id)}
                                onToggle={(next) =>
                                    enable.mutate({ id: p.id, enabled: next })
                                }
                                onUninstall={() => setConfirming(p)}
                                onViewLogs={() => setLogsTarget(p)}
                                latest={latestOf(p)}
                                onUpgrade={() => setUpgrading(p)}
                            />
                        ))}
                    </ul>
                </section>
            )}

            {heldBackOnly.length > 0 && (
                <section>
                    <SectionHeading>
                        Held back ({heldBackOnly.length})
                    </SectionHeading>
                    <ul
                        style={{
                            listStyle: "none",
                            padding: 0,
                            margin: 0,
                            display: "flex",
                            flexDirection: "column",
                            gap: space[2],
                        }}
                    >
                        {heldBackOnly.map((b) => (
                            <li
                                key={b.plugin_id}
                                style={{
                                    border: `1px solid ${palette.border}`,
                                    borderRadius: radius.lg,
                                    padding: space[3],
                                    background: palette.surface,
                                }}
                            >
                                <div
                                    style={{
                                        fontSize: font.size.xs,
                                        color: palette.textMuted,
                                        fontFamily: font.mono,
                                    }}
                                >
                                    {b.plugin_id}
                                </div>
                                <HeldBackNotice block={b} />
                            </li>
                        ))}
                    </ul>
                </section>
            )}

            {available.length > 0 && (
                <section>
                    <SectionHeading>
                        Available ({available.length})
                    </SectionHeading>
                    <ul
                        style={{
                            listStyle: "none",
                            padding: 0,
                            margin: 0,
                            display: "flex",
                            flexDirection: "column",
                            gap: space[2],
                        }}
                    >
                        {available.map((p) => (
                            <AvailablePluginRow
                                key={p.id}
                                plugin={p}
                                installing={
                                    installSystem.isPending &&
                                    installSystem.variables?.p.id === p.id
                                }
                                onInstall={() => installSystem.mutate({ p })}
                            />
                        ))}
                    </ul>
                </section>
            )}

            <AlertDialog
                open={confirming !== null}
                onOpenChange={(open) => {
                    if (!open) {
                        setConfirming(null);
                        setPurgeState(false);
                    }
                }}
            >
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>
                            Uninstall {confirming?.name}?
                        </AlertDialogTitle>
                        <AlertDialogDescription>
                            The plugin will be removed from this agent. Any RPC
                            or stream that depends on it will fail until it's
                            reinstalled.
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <div className="flex items-center gap-2 px-1">
                        <Checkbox
                            id="purge-state"
                            checked={purgeState}
                            onCheckedChange={(v) => setPurgeState(v === true)}
                        />
                        <Label htmlFor="purge-state" className="text-sm">
                            Also purge plugin state (host_kv data)
                        </Label>
                    </div>
                    <AlertDialogFooter>
                        <AlertDialogCancel>Cancel</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={() => {
                                if (!confirming) return;
                                uninstall.mutate({
                                    id: confirming.id,
                                    purgeState,
                                });
                            }}
                            disabled={uninstall.isPending}
                        >
                            Uninstall
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>

            <PluginLogsDrawer
                projectID={projectID}
                hostID={hostID}
                plugin={logsTarget}
                onClose={() => setLogsTarget(null)}
            />

            <UpgradePluginDialog
                open={upgrading !== null}
                projectID={projectID}
                agentID={agentID}
                plugin={upgrading}
                latest={upgrading ? latestOf(upgrading) : undefined}
                onClose={() => setUpgrading(null)}
                onUpgraded={() => {
                    void queryClient.invalidateQueries({ queryKey });
                    void queryClient.invalidateQueries({ queryKey: ["plugin-updates", projectID] });
                }}
            />

            <InstallFromMarketplaceDialog
                open={installerOpen}
                projectID={projectID}
                agentID={agentID}
                onClose={() => setInstallerOpen(false)}
                onInstalled={() => {
                    void queryClient.invalidateQueries({ queryKey });
                }}
            />

            <InstallFromFilesDialog
                open={filesInstallerOpen}
                projectID={projectID}
                agentID={agentID}
                onClose={() => setFilesInstallerOpen(false)}
                onInstalled={() => {
                    void queryClient.invalidateQueries({ queryKey });
                }}
            />
        </div>
    );
}

/**
 * HeldBackNotice explains why the server is not putting a plugin
 * version on this agent, e.g. "v2.0.3 held back: needs agent upgrade:
 * missing host_fs_listdir_page".
 */
/** What a held-back plugin breaks and how to fix it (#463). */
function heldBackHint(block: PluginInstallBlock): string {
    const views = viewsNeedingPlugin(block.plugin_id);
    const affects = views.length > 0 ? ` Affects: ${views.join(", ")}.` : "";
    const fix = block.reason.startsWith("needs agent upgrade")
        ? " Upgrade the agent (Info tab, build version) to install it."
        : "";
    return `.${affects}${fix}`;
}

function HeldBackNotice({ block }: { block: PluginInstallBlock }) {
    return (
        <div
            role="status"
            data-testid={`held-back-${block.plugin_id}`}
            style={{
                display: "flex",
                alignItems: "flex-start",
                gap: space[1],
                marginTop: space[1],
                fontSize: font.size.xs,
                color: palette.warning,
                lineHeight: 1.4,
            }}
        >
            <AlertTriangle className="size-3.5 shrink-0" style={{ marginTop: 2 }} />
            <span>
                v{block.version} held back: {block.reason}
                {heldBackHint(block)}
            </span>
        </div>
    );
}

function PluginRow({
    plugin,
    block,
    latest,
    onToggle,
    onUninstall,
    onViewLogs,
    onUpgrade,
}: {
    plugin: InstalledPlugin;
    /** Set when a newer version is held back from this agent. */
    block?: PluginInstallBlock;
    /** A newer marketplace version from the same publisher. */
    latest?: string;
    onToggle: (next: boolean) => void;
    onUninstall: () => void;
    onViewLogs: () => void;
    onUpgrade: () => void;
}) {
    return (
        <li
            style={{
                border: `1px solid ${palette.border}`,
                borderRadius: radius.lg,
                padding: space[3],
                background: palette.surface,
                display: "flex",
                alignItems: "center",
                gap: space[3],
            }}
        >
            <div style={{ flex: 1, minWidth: 0 }}>
                <div
                    style={{
                        display: "flex",
                        alignItems: "baseline",
                        gap: space[2],
                    }}
                >
                    <span
                        style={{
                            fontSize: font.size.base,
                            fontWeight: 600,
                            color: palette.textPrimary,
                        }}
                    >
                        {plugin.name}
                    </span>
                    <Mono color={palette.textMuted}>
                        v{plugin.version}
                    </Mono>
                    <PublisherBadge status={plugin.publisher_status} keyID={plugin.publisher_key_id} />
                    {latest && (
                        <Button
                            size="sm"
                            variant="outline"
                            className="h-6 px-2 text-xs"
                            data-testid={`plugin-update-${plugin.id}`}
                            onClick={onUpgrade}
                        >
                            <ArrowUpCircle className="size-3.5" />
                            Update to v{latest}
                        </Button>
                    )}
                </div>
                <div
                    style={{
                        fontSize: font.size.xs,
                        color: palette.textMuted,
                        fontFamily: font.mono,
                    }}
                >
                    {plugin.id}
                </div>
                {block && <HeldBackNotice block={block} />}
                {plugin.granted_capabilities.length > 0 && (
                    <div
                        style={{
                            display: "flex",
                            flexWrap: "wrap",
                            gap: space[1],
                            marginTop: space[1],
                        }}
                    >
                        {plugin.granted_capabilities.map((c) => (
                            <span
                                key={c}
                                style={{
                                    fontSize: font.size.xs,
                                    background: palette.surfaceHover,
                                    color: palette.textPrimary,
                                    padding: "2px 6px",
                                    borderRadius: radius.sm,
                                    fontFamily: font.mono,
                                }}
                            >
                                {c}
                            </span>
                        ))}
                    </div>
                )}
            </div>

            <div style={{ display: "flex", alignItems: "center", gap: space[2] }}>
                <Label
                    htmlFor={`enable-${plugin.id}`}
                    className="text-xs text-muted-foreground"
                >
                    Enabled
                </Label>
                <Switch
                    id={`enable-${plugin.id}`}
                    aria-label="Enabled"
                    checked={plugin.enabled}
                    onCheckedChange={(next) => onToggle(next)}
                />
                <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                        <Button
                            variant="ghost"
                            size="icon"
                            aria-label="More actions"
                        >
                            <MoreHorizontal className="size-4" />
                        </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                        <DropdownMenuItem onClick={onViewLogs}>
                            <ScrollText className="size-4" />
                            View logs
                        </DropdownMenuItem>
                        <DropdownMenuItem onClick={onUpgrade}>
                            <History className="size-4" />
                            Change version…
                        </DropdownMenuItem>
                        <DropdownMenuItem
                            onClick={onUninstall}
                            variant="destructive"
                        >
                            <Trash2 className="size-4" />
                            Uninstall
                        </DropdownMenuItem>
                    </DropdownMenuContent>
                </DropdownMenu>
            </div>
        </li>
    );
}

function SectionHeading({ children }: { children: React.ReactNode }) {
    return (
        <h3
            style={{
                fontSize: font.size.xs,
                fontWeight: 600,
                textTransform: "uppercase",
                letterSpacing: 0.6,
                color: palette.textMuted,
                margin: 0,
                marginBottom: space[2],
            }}
        >
            {children}
        </h3>
    );
}

function AvailablePluginRow({
    plugin,
    installing,
    onInstall,
}: {
    plugin: SystemPlugin;
    installing: boolean;
    onInstall: () => void;
}) {
    return (
        <li
            style={{
                border: `1px solid ${palette.border}`,
                borderRadius: radius.lg,
                padding: space[3],
                background: palette.surface,
                display: "flex",
                alignItems: "center",
                gap: space[3],
            }}
        >
            <div style={{ flex: 1, minWidth: 0 }}>
                <div
                    style={{
                        display: "flex",
                        alignItems: "baseline",
                        gap: space[2],
                    }}
                >
                    <span
                        style={{
                            fontSize: font.size.base,
                            fontWeight: 600,
                            color: palette.textPrimary,
                        }}
                    >
                        {plugin.name}
                    </span>
                    <Mono color={palette.textMuted}>
                        v{plugin.version}
                    </Mono>
                </div>
                <div
                    style={{
                        fontSize: font.size.xs,
                        color: palette.textMuted,
                        fontFamily: font.mono,
                    }}
                >
                    {plugin.id}
                </div>
                {plugin.description && (
                    <div
                        style={{
                            fontSize: font.size.xs,
                            color: palette.textMuted,
                            marginTop: space[1],
                            lineHeight: 1.4,
                        }}
                    >
                        {plugin.description}
                    </div>
                )}
                {plugin.capabilities.length > 0 && (
                    <div
                        style={{
                            display: "flex",
                            flexWrap: "wrap",
                            gap: space[1],
                            marginTop: space[1],
                        }}
                    >
                        {plugin.capabilities.map((c) => (
                            <span
                                key={c}
                                style={{
                                    fontSize: font.size.xs,
                                    background: palette.surfaceHover,
                                    color: palette.textPrimary,
                                    padding: "2px 6px",
                                    borderRadius: radius.sm,
                                    fontFamily: font.mono,
                                }}
                            >
                                {c}
                            </span>
                        ))}
                    </div>
                )}
            </div>

            <Button
                size="sm"
                variant="outline"
                onClick={onInstall}
                disabled={installing}
            >
                {installing ? (
                    <>
                        <Loader2 className="size-3.5 animate-spin" />
                        Installing
                    </>
                ) : (
                    <>
                        <Download className="size-3.5" />
                        Install
                    </>
                )}
            </Button>
        </li>
    );
}
