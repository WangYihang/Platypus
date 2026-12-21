import { useMemo, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import CapabilityConfirmDialog, { type DeclaredCapability } from "@/components/CapabilityConfirmDialog";
import StatusPill from "@/components/StatusPill";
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
import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { type Host, MAX_BULK_AGENTS } from "@/lib/api";
import {
    type BulkInstallResponse,
    type BulkInstallRow,
    type BulkInstallSource,
    type ScopeApproval,
    bulkInstallPlugin,
} from "@/lib/api/agents/plugins";
import type { MarketplacePlugin } from "@/lib/api/marketplace";
import { MarketplacePicker, pickedDeclared } from "@/pages/host/plugins/MarketplacePicker";
import {
    PluginFilesPicker,
    type PluginFilesState,
    readPluginBuild,
    usePluginFiles,
} from "@/pages/host/plugins/PluginFilesPicker";
import { explainBulkInstallRow, explainInstallError } from "@/pages/host/plugins/installErrors";

import BulkTargetList from "./BulkTargetList";
import CopyFailedHostsButton from "./CopyFailedHostsButton";
import ScopeApprovalGroups from "./ScopeApprovalGroups";
import {
    countInstallOutcomes,
    hostLabel,
    type InstallOutcome,
    installStatusLabel,
    mergeBulkRows,
    targetsFromHosts,
} from "./bulkTargets";

/** The plugin build chosen in the first step. */
type Picked = { kind: "marketplace"; plugin: MarketplacePlugin } | { kind: "files" };

interface PluginRef {
    id: string;
    name: string;
    version: string;
    declared: DeclaredCapability[];
}

const outcomeTone: Record<InstallOutcome, "success" | "warning" | "danger" | "neutral"> = {
    installed: "success",
    failed: "danger",
    incompatible: "warning",
    offline: "neutral",
    in_progress: "warning",
    needs_approval: "warning",
    up_to_date: "success",
};

const outcomeLabel: Record<InstallOutcome, string> = {
    installed: "installed",
    failed: "failed",
    incompatible: "incompatible",
    offline: "offline",
    in_progress: "outcome unknown",
    needs_approval: "needs approval",
    up_to_date: "up to date",
};

// BulkInstallPluginDialog installs one plugin on the previewed hosts
// of a tag-filtered list (#508): pick a marketplace version or the
// files of a self-built plugin, untick hosts, grant capabilities once
// for all of them, confirm. The server takes the build once and
// installs it on each host, four at a time; the dialog then shows
// each host's outcome.
export default function BulkInstallPluginDialog({
    projectID,
    hosts,
    selector,
    open,
    onOpenChange,
}: {
    projectID: string;
    hosts: readonly Host[];
    selector: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const files = usePluginFiles(open);
    const [picked, setPicked] = useState<Picked | null>(null);
    const [selected, setSelected] = useState<Set<string>>(
        () => new Set(hosts.filter((h) => h.agent_id).map((h) => h.id)),
    );
    const [granting, setGranting] = useState(false);
    const [granted, setGranted] = useState<string[] | null>(null);
    const [results, setResults] = useState<BulkInstallResponse | null>(null);
    // The grant of the last run, for approving its scope changes.
    const [usedCaps, setUsedCaps] = useState<string[]>([]);

    const agentIDs = useMemo(() => targetsFromHosts(hosts.filter((h) => selected.has(h.id))), [hosts, selected]);
    const n = agentIDs.length;
    const plugin = pluginRef(picked, files);

    const run = useMutation({
        mutationFn: async (v: { caps: string[]; agents: string[]; approve?: ScopeApproval }) =>
            bulkInstallPlugin(projectID, v.agents, selector, await sourceOf(picked!, files, v.caps), v.approve),
        onSuccess: (res, v) => {
            // An approval runs again on some hosts: their rows replace
            // the earlier ones.
            const all = v.approve && results ? { ...res, results: mergeBulkRows(results.results, res.results) } : res;
            setResults(all);
            setUsedCaps(v.caps);
            const c = countInstallOutcomes(all.results);
            (c.installed === all.results.length ? toast.success : toast.warning)(
                `${all.plugin_id}: installed on ${c.installed} of ${all.results.length} hosts`,
            );
        },
        onError: (e) => toast.error(`Install plugin: ${explainInstallError(e)}`),
        onSettled: () => setGranted(null),
    });

    const names = useMemo(
        () => new Map(hosts.filter((h) => h.agent_id).map((h) => [h.agent_id as string, hostLabel(h)])),
        [hosts],
    );

    return (
        <Dialog open={open} onOpenChange={(o) => !run.isPending && onOpenChange(o)}>
            <DialogContent className="sm:max-w-3xl" data-testid="bulk-install-dialog">
                <DialogHeader>
                    <DialogTitle>
                        Install {plugin ? `${plugin.name} ${plugin.version}` : "a plugin"} on {hostsLabel(n)}
                    </DialogTitle>
                    <DialogDescription>
                        {selector ? <>Hosts matching <span className="font-mono">{selector}</span>, as listed when this opened. </> : null}
                        Each agent checks the plugin's signature before it installs it.
                    </DialogDescription>
                </DialogHeader>

                {results ? (
                    <>
                        <InstallResults response={results} names={names} />
                        <ScopeApprovalGroups
                            rows={results.results}
                            names={names}
                            verb="install on"
                            busy={run.isPending}
                            onApprove={(approve, agents) => run.mutate({ caps: usedCaps, agents, approve })}
                        />
                    </>
                ) : run.isPending ? (
                    <Installing n={n} />
                ) : !picked ? (
                    <PickBuild files={files} onPick={setPicked} />
                ) : (
                    <>
                        <BulkTargetList hosts={hosts} selected={selected} onChange={setSelected} />
                        {n > MAX_BULK_AGENTS && (
                            <p className="text-sm text-danger">
                                At most {MAX_BULK_AGENTS} hosts per install; untick {n - MAX_BULK_AGENTS}.
                            </p>
                        )}
                    </>
                )}

                <DialogFooter>
                    <Footer
                        step={results ? "results" : run.isPending ? "running" : picked ? "targets" : "pick"}
                        canNext={n > 0 && n <= MAX_BULK_AGENTS}
                        onBack={() => setPicked(null)}
                        onNext={() => setGranting(true)}
                        onClose={() => onOpenChange(false)}
                    />
                </DialogFooter>

                {plugin && (
                    <CapabilityConfirmDialog
                        open={granting}
                        onOpenChange={(o) => !o && setGranting(false)}
                        pluginID={plugin.id}
                        pluginVersion={plugin.version}
                        pluginName={plugin.name}
                        declared={plugin.declared}
                        onApprove={(caps) => {
                            setGranting(false);
                            setGranted(caps);
                        }}
                    />
                )}

                <ConfirmInstall
                    plugin={plugin}
                    n={n}
                    granted={granted}
                    onCancel={() => !run.isPending && setGranted(null)}
                    onConfirm={(caps) => run.mutate({ caps, agents: agentIDs })}
                />
            </DialogContent>
        </Dialog>
    );
}

// ConfirmInstall is the last check: the plugin, how many hosts, and
// the capabilities granted on all of them.
function ConfirmInstall({
    plugin,
    n,
    granted,
    onCancel,
    onConfirm,
}: {
    plugin: PluginRef | null;
    n: number;
    granted: string[] | null;
    onCancel: () => void;
    onConfirm: (granted: string[]) => void;
}) {
    return (
        <AlertDialog open={granted !== null} onOpenChange={(o) => !o && onCancel()}>
            <AlertDialogContent>
                <AlertDialogHeader>
                    <AlertDialogTitle>
                        Install {plugin?.name} {plugin?.version} on {hostsLabel(n)}?
                    </AlertDialogTitle>
                    <AlertDialogDescription>
                        Granting {granted?.length ? granted.join(", ") : "no capabilities"} on every host.
                        The server installs it on four hosts at a time and keeps going if you close
                        this tab; offline hosts are reported, not retried.
                    </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                    <AlertDialogCancel>Cancel</AlertDialogCancel>
                    <AlertDialogAction
                        data-testid="bulk-install-confirm"
                        onClick={(e) => {
                            e.preventDefault();
                            if (granted) onConfirm(granted);
                        }}
                    >
                        Install on {hostsLabel(n)}
                    </AlertDialogAction>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}

function hostsLabel(n: number): string {
    return n === 1 ? "1 host" : `${n} hosts`;
}

/** The chosen plugin's id, name, version and requested capabilities. */
function pluginRef(picked: Picked | null, files: PluginFilesState): PluginRef | null {
    if (picked?.kind === "marketplace") {
        const p = picked.plugin;
        return { id: p.plugin_id, name: p.name, version: p.version, declared: pickedDeclared(p) };
    }
    if (picked?.kind === "files" && files.info) {
        const i = files.info;
        return { id: i.plugin_id, name: i.name, version: i.version, declared: i.capabilities };
    }
    return null;
}

async function sourceOf(picked: Picked, files: PluginFilesState, caps: string[]): Promise<BulkInstallSource> {
    if (picked.kind === "marketplace") {
        const p = picked.plugin;
        return { kind: "marketplace", pluginID: p.plugin_id, version: p.version, grantedCapabilities: caps };
    }
    return { kind: "files", build: await readPluginBuild(files.files, files.info!, caps) };
}

// PickBuild chooses the build: a marketplace version (a click picks
// it) or the four files of a self-built plugin.
function PickBuild({ files, onPick }: { files: PluginFilesState; onPick: (p: Picked) => void }) {
    return (
        <Tabs defaultValue="marketplace">
            <TabsList>
                <TabsTrigger value="marketplace">Marketplace</TabsTrigger>
                <TabsTrigger value="files">From files</TabsTrigger>
            </TabsList>
            <TabsContent value="marketplace">
                <MarketplacePicker open onPick={(plugin) => onPick({ kind: "marketplace", plugin })} />
            </TabsContent>
            <TabsContent value="files" className="flex flex-col gap-3">
                <PluginFilesPicker state={files} />
                <div className="flex justify-end">
                    <Button disabled={!files.ready} onClick={() => onPick({ kind: "files" })} data-testid="bulk-install-files-next">
                        Choose hosts
                    </Button>
                </div>
            </TabsContent>
        </Tabs>
    );
}

function Footer({
    step,
    canNext,
    onBack,
    onNext,
    onClose,
}: {
    step: "pick" | "targets" | "running" | "results";
    canNext: boolean;
    onBack: () => void;
    onNext: () => void;
    onClose: () => void;
}) {
    if (step === "results") return <Button variant="outline" onClick={onClose}>Close</Button>;
    return (
        <>
            {step === "targets" && (
                <Button variant="outline" onClick={onBack}>
                    Back
                </Button>
            )}
            <Button variant="outline" onClick={onClose} disabled={step === "running"}>
                Cancel
            </Button>
            {step !== "pick" && (
                <Button disabled={!canNext || step === "running"} onClick={onNext} data-testid="bulk-install-next">
                    Review capabilities
                </Button>
            )}
        </>
    );
}

function Installing({ n }: { n: number }) {
    return (
        <div className="flex flex-col items-center gap-2 p-6 text-sm text-text-secondary">
            <Loader2 className="size-6 animate-spin" />
            Installing on {hostsLabel(n)}, four at a time…
        </div>
    );
}

export function InstallResults({ response, names }: { response: BulkInstallResponse; names: ReadonlyMap<string, string> }) {
    const counts = useMemo(() => countInstallOutcomes(response.results), [response]);
    const name = (r: BulkInstallRow) => names.get(r.agent_id) ?? r.agent_id;
    const failed = response.results.filter((r) => r.status !== "installed").map(name);
    return (
        <div className="flex flex-col gap-3" data-testid="bulk-install-results">
            <div className="flex flex-wrap items-center gap-2 text-sm" data-testid="bulk-install-summary">
                {(Object.keys(outcomeLabel) as InstallOutcome[])
                    .filter((k) => k === "installed" || counts[k] > 0)
                    .map((k) => (
                        <StatusPill key={k} tone={outcomeTone[k]}>
                            {counts[k]} {outcomeLabel[k]}
                        </StatusPill>
                    ))}
                <CopyFailedHostsButton names={failed} />
            </div>
            <div className="max-h-[50vh] overflow-auto rounded-md border border-border">
                <table className="w-full text-sm">
                    <thead className="sticky top-0 bg-background text-left text-xs text-text-secondary">
                        <tr>
                            <th className="px-2 py-1.5">Host</th>
                            <th className="px-2 py-1.5">Status</th>
                            <th className="px-2 py-1.5">Detail</th>
                        </tr>
                    </thead>
                    <tbody>
                        {response.results.map((r) => (
                            <tr
                                key={r.agent_id}
                                data-testid={`bulk-install-row-${r.agent_id}`}
                                data-outcome={r.status}
                                className="border-t border-border"
                            >
                                <td className="px-2 py-1.5 font-medium whitespace-nowrap">{name(r)}</td>
                                <td className="px-2 py-1.5">
                                    <StatusPill tone={outcomeTone[r.status]}>{installStatusLabel(r)}</StatusPill>
                                </td>
                                <td className="px-2 py-1.5 text-xs text-text-secondary">{explainBulkInstallRow(r)}</td>
                            </tr>
                        ))}
                    </tbody>
                </table>
            </div>
        </div>
    );
}
