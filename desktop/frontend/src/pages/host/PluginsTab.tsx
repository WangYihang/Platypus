import { Suspense, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
    AlertTriangle,
    ArrowUpCircle,
    Download,
    History,
    MoreHorizontal,
    Plus,
    ScrollText,
    Trash2,
    Upload,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Label } from "@/components/ui/label";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

import { space } from "../../layout/theme";
import { humanizeError } from "../../lib/humanizeError";
import { explainInstallError, installFailureHint } from "./plugins/installErrors";
import {
    InstalledPlugin,
    PluginInstallBlock,
    REPORT_METHOD,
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
import { usePluginLatest } from "./plugins/usePluginLatest";
import InstallFromMarketplaceDialog from "./plugins/InstallFromMarketplaceDialog";
import InstallFromFilesDialog from "./plugins/InstallFromFilesDialog";
import { viewsNeedingPlugin } from "./views";
import StateView from "@/components/StateView";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import CapabilityConfirmDialog from "@/components/CapabilityConfirmDialog";
import CheckboxLabel from "@/components/CheckboxLabel";
import { HostActionButton } from "./HostContext";
import PluginItem from "./PluginItem";
import { lazyPart } from "@/components/lazyPart";
import { t, useT, withTexts } from "@/i18n";

const UpgradePluginDialog = lazyPart(withTexts(() => import("./plugins/UpgradePluginDialog"), "plugins"), ({ open, onClose }) => ({
    open,
    onOpenChange: (o) => !o && onClose(),
}));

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

// The plugins that the agent has: switch on and off, uninstall, with their state if wanted,
// and read their log, which the server keeps.
export default function PluginsTab({
    projectID,
    hostID,
    agentID,
    hostOS,
    active,
}: Props) {
    const t = useT();
    const queryClient = useQueryClient();

    // The key of useInstalledPluginIDs: an install or removal here also
    // refreshes the marks of the sidebar and the views themselves.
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

    async function uninstall() {
        if (!confirming) return;
        await uninstallPlugin(projectID, agentID, confirming.id, { purgeState });
        toast.success(t("host:plugins.uninstalled"));
        void queryClient.invalidateQueries({ queryKey });
    }

    const [logsTarget, setLogsTarget] = useState<InstalledPlugin | null>(null);
    const [upgrading, setUpgrading] = useState<InstalledPlugin | null>(null);
    // Newest marketplace version per installed plugin (#475).
    const latestOf = usePluginLatest(projectID, active && agentID !== "");
    const [installerOpen, setInstallerOpen] = useState(false);
    const [filesInstallerOpen, setFilesInstallerOpen] = useState(false);
    // The plugin whose permissions are shown before the install, in the address, as the
    // marketplace links to it.
    const [params, setParams] = useSearchParams();

    // installFromSystem mutation — separate from the marketplace
    // install path because the trust source (system publisher key)
    // and the artefact store (server-side bundle) are distinct.
    const installSystem = useMutation({
        mutationFn: (vars: { p: SystemPlugin; granted?: string[] }) =>
            installFromSystem(projectID, agentID, {
                pluginID: vars.p.id,
                version: vars.p.version,
                // One that every host gets has all it asks for, as if it had come by itself.
                grantedCapabilities: vars.granted ?? vars.p.capabilities ?? [],
            }),
        onSuccess: (res, vars) => {
            if (res.status === "installed") toast.success(t("host:plugins.installed", { plugin: vars.p.name }));
            else toast.error(installFailureHint(res) ?? `${vars.p.name}: ${res.status}`);
            setParams({}, { replace: true });
            void queryClient.invalidateQueries({ queryKey });
            void queryClient.invalidateQueries({ queryKey: compatKey });
        },
        onError: (err) => toast.error(explainInstallError(err)),
    });

    // Before the early returns below, as every render must call the same hooks. useMemo
    // because `?? []` is a new array each time, which would run the effects below again.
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
    const asked = available.find((p) => p.id === params.get("install"));

    // Every guard lives here, below the last hook. The
    // agent-not-enrolled check used to sit up next to the queries,
    // above seven other hooks — so the render that saw agentID become
    // non-empty called seven more hooks than the one before it, which
    // is the "Rendered more hooks than during the previous render"
    // crash. The queries already decline to fire via their `enabled`
    // predicate, so nothing is fetched while we are in this state.
    if (agentID === "") {
        return (
            <StateView state="empty"
                title={t("host:plugins.notEnrolled")}
                description={t("host:plugins.notEnrolledWhy")}
            />
        );
    }

    if (!plugins.data) {
        return <StateView state="loading" what={t("host:plugins.these")} error={plugins.error} onRetry={plugins.refetch} />;
    }

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <div style={{ display: "flex", justifyContent: "flex-end", gap: space[2] }}>
                <Button size="sm" variant="outline" onClick={() => setFilesInstallerOpen(true)}>
                    <Upload className="size-3.5" />
                    {t("host:plugins.fromFiles")}
                </Button>
                <Button size="sm" onClick={() => setInstallerOpen(true)}>
                    <Plus className="size-3.5" />
                    {t("host:plugins.fromMarketplace")}
                </Button>
            </div>
            <InlineError error={plugins.error} onRetry={plugins.refetch} />
            {list.length === 0 ? (
                <StateView state="empty"
                    title={t("host:plugins.none")}
                    description={t("host:plugins.noneHint")}
                />
            ) : (
                <section>
                    <SectionHeading>
                        {t("host:plugins.groups.installed", { n: list.length })}
                    </SectionHeading>
                    <ul className="grid gap-2">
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
                        {t("host:plugins.groups.heldBack", { n: heldBackOnly.length })}
                    </SectionHeading>
                    <ul className="grid gap-2">
                        {heldBackOnly.map((b) => (
                            <PluginItem key={b.plugin_id} id={b.plugin_id} name={b.plugin_id}>
                                <HeldBackNotice block={b} />
                            </PluginItem>
                        ))}
                    </ul>
                </section>
            )}

            {available.length > 0 && (
                <section>
                    <SectionHeading>
                        {t("host:plugins.groups.available", { n: available.length })}
                    </SectionHeading>
                    <ul className="grid gap-2">
                        {available.map((p) => (
                            <AvailablePluginRow
                                key={p.id}
                                plugin={p}
                                installing={
                                    installSystem.isPending &&
                                    installSystem.variables?.p.id === p.id
                                }
                                onInstall={() => (p.optional ? setParams({ install: p.id }) : installSystem.mutate({ p }))}
                            />
                        ))}
                    </ul>
                </section>
            )}

            {asked && (
                <CapabilityConfirmDialog
                    open
                    onOpenChange={() => setParams({}, { replace: true })}
                    pluginID={asked.id}
                    pluginVersion={asked.version}
                    pluginName={asked.name}
                    declared={asked.scopes}
                    onApprove={async (granted) => {
                        await installSystem.mutateAsync({ p: asked, granted }).catch(() => undefined); // onError said why
                    }}
                />
            )}

            <ConfirmDialog
                open={confirming !== null}
                onOpenChange={(open) => {
                    if (!open) {
                        setConfirming(null);
                        setPurgeState(false);
                    }
                }}
                title={t("host:plugins.uninstall.title", { plugin: confirming?.name ?? "" })}
                description={t("host:plugins.uninstall.what")}
                confirmLabel={t("host:plugins.uninstall.do")}
                destructive
                onConfirm={uninstall}
            >
                <CheckboxLabel checked={purgeState} onChange={setPurgeState}>
                    {t("host:plugins.uninstall.purge")}
                </CheckboxLabel>
            </ConfirmDialog>

            <PluginLogsDrawer
                projectID={projectID}
                hostID={hostID}
                plugin={logsTarget}
                onClose={() => setLogsTarget(null)}
            />

            {upgrading && (
                <Suspense fallback={null}>
                    <UpgradePluginDialog
                        open
                        projectID={projectID}
                        agentID={agentID}
                        plugin={upgrading}
                        latest={latestOf(upgrading)}
                        onClose={() => setUpgrading(null)}
                        onUpgraded={() => {
                            void queryClient.invalidateQueries({ queryKey });
                            void queryClient.invalidateQueries({ queryKey: ["plugin-updates", projectID] });
                        }}
                    />
                </Suspense>
            )}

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
/** Why a plugin is held back, what that breaks and how to fix it (#463). */
function heldBack(block: PluginInstallBlock): string {
    const views = viewsNeedingPlugin(block.plugin_id);
    return [
        t("host:plugins.heldBack.why", { version: block.version, reason: block.reason }),
        views.length > 0 && t("host:plugins.heldBack.affects", { views: views.join(t("common:comma")) }),
        block.reason.startsWith("needs agent upgrade") && t("host:plugins.heldBack.fix"),
    ]
        .filter(Boolean)
        .join(t("common:space"));
}

function HeldBackNotice({ block }: { block: PluginInstallBlock }) {
    return (
        <p
            role="status"
            data-testid={`held-back-${block.plugin_id}`}
            className="flex gap-1.5 text-xs text-warning"
        >
            <AlertTriangle className="mt-px size-3.5 shrink-0" />
            <span>{heldBack(block)}</span>
        </p>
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
    const t = useT();
    return (
        <PluginItem
            id={plugin.id}
            name={plugin.name}
            version={plugin.version}
            capabilities={plugin.granted_capabilities}
            badges={
                <>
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
                            {t("host:plugins.update", { version: latest })}
                        </Button>
                    )}
                </>
            }
            actions={
                <>
                    {plugin.enabled && plugin.methods?.includes(REPORT_METHOD) && (
                        <HostActionButton needs="rpc:invoke" size="sm" variant="outline" asChild>
                            <Link to={`?report=${encodeURIComponent(plugin.id)}`}>{t("host:plugins.report")}</Link>
                        </HostActionButton>
                    )}
                    <Label
                        htmlFor={`enable-${plugin.id}`}
                        className="text-xs text-muted-foreground"
                    >
                        {t("host:plugins.enabled")}
                    </Label>
                    <Switch
                        id={`enable-${plugin.id}`}
                        aria-label={t("host:plugins.enabled")}
                        checked={plugin.enabled}
                        onCheckedChange={(next) => onToggle(next)}
                    />
                    <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                            <Button
                                variant="ghost"
                                size="icon"
                                aria-label={t("common:actions.more")}
                            >
                                <MoreHorizontal className="size-4" />
                            </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                            <DropdownMenuItem onClick={onViewLogs}>
                                <ScrollText className="size-4" />
                                {t("host:plugins.logs")}
                            </DropdownMenuItem>
                            <DropdownMenuItem onClick={onUpgrade}>
                                <History className="size-4" />
                                {t("host:plugins.changeVersion")}
                            </DropdownMenuItem>
                            <DropdownMenuItem
                                onClick={onUninstall}
                                variant="destructive"
                            >
                                <Trash2 className="size-4" />
                                {t("host:plugins.uninstall.do")}
                            </DropdownMenuItem>
                        </DropdownMenuContent>
                    </DropdownMenu>
                </>
            }
        >
            {block && <HeldBackNotice block={block} />}
            {plugin.withdrawn_reason && (
                <Alert
                    tone="danger"
                    className="mt-1"
                    title={t("plugins:withdrawn.title")}
                    action={
                        <Button size="sm" variant="destructive" onClick={onUninstall}>
                            {t("host:plugins.uninstall.do")}
                        </Button>
                    }
                >
                    {t("plugins:withdrawn.installed", { reason: plugin.withdrawn_reason })}
                </Alert>
            )}
        </PluginItem>
    );
}

function SectionHeading({ children }: { children: React.ReactNode }) {
    return (
        <h2 className="mb-2 text-sm font-semibold">
            {children}
        </h2>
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
    const t = useT();
    return (
        <PluginItem
            id={plugin.id}
            name={plugin.name}
            version={plugin.version}
            description={plugin.description}
            capabilities={plugin.capabilities}
            actions={
                <Button size="sm" variant="outline" onClick={onInstall} loading={installing}>
                    <Download />
                    {t("common:actions.install")}
                </Button>
            }
        />
    );
}
