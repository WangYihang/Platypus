import { useMemo, useState } from "react";
import { type UseQueryResult, useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";

import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import {
    type InstalledPlugin,
    type PluginUpgradePreview,
    type ScopeApproval,
    listAllPluginUpdates,
    previewPluginUpgrade,
    upgradePlugin,
} from "@/lib/api/agents/plugins";
import { pluginVersions } from "@/lib/api/marketplace";
import { useResetOnOpen } from "@/lib/useOnValueChange";

import ApproveScopeChange from "./ApproveScopeChange";
import PublisherBadge from "./PublisherBadge";
import { explainInstallError, explainPublisher, installFailureHint, scopeChangeOf } from "./installErrors";
import { compareVersions, updateKey } from "./pluginVersions";
import StateView from "@/components/StateView";
import OptionSelect from "@/components/OptionSelect";
import Field from "@/components/Field";
import { Alert } from "@/components/ui/alert";

/**
 * usePluginLatest reads the project's available plugin updates (#475)
 * and answers, per installed plugin, the newest marketplace version
 * signed by the same key when it is newer than the one installed.
 */
export function usePluginLatest(projectID: string, enabled: boolean) {
    const updates = useQuery({
        queryKey: ["plugin-updates", projectID],
        queryFn: () => listAllPluginUpdates(projectID),
        enabled,
        refetchOnWindowFocus: false,
        retry: false,
    });
    const latest = useMemo(
        () => new Map((updates.data ?? []).map((u) => [updateKey(u.plugin_id, u.publisher_key_id), u.latest_version])),
        [updates.data],
    );
    return (p: InstalledPlugin): string | undefined => {
        const v = latest.get(updateKey(p.id, p.publisher_key_id));
        return v && compareVersions(v, p.version) > 0 ? v : undefined;
    };
}

const DIRECTION: Record<PluginUpgradePreview["direction"], string> = {
    upgrade: "Upgrade",
    downgrade: "Roll back",
    reinstall: "Reinstall",
};

// UpgradePluginDialog moves one host's plugin to another marketplace
// version (#475): newer is an upgrade, older a rollback. It previews
// the version on the agent (publisher, compatibility and the scope
// change against what runs now) and, when the change widens what the
// plugin may do, asks for approval before it sends the change's
// digest with the upgrade.
export default function UpgradePluginDialog({
    open,
    projectID,
    agentID,
    plugin,
    latest,
    onClose,
    onUpgraded,
}: {
    open: boolean;
    projectID: string;
    agentID: string;
    plugin: InstalledPlugin | null;
    /** The newest version, preselected. */
    latest?: string;
    onClose: () => void;
    onUpgraded: () => void;
}) {
    const [picked, setPicked] = useState<string | null>(null);
    useResetOnOpen(open, () => setPicked(null));
    const pluginID = plugin?.id ?? "";

    const versions = useQuery({
        queryKey: ["marketplace", "versions", pluginID],
        queryFn: () => pluginVersions(pluginID),
        enabled: open && !!plugin,
        refetchOnWindowFocus: false,
    });
    const choices = useMemo(
        () => (versions.data ?? []).map((v) => v.version).sort((a, b) => compareVersions(b, a)),
        [versions.data],
    );
    const target = picked ?? latest ?? choices.find((v) => v !== plugin?.version) ?? null;

    const preview = useQuery({
        queryKey: ["plugin-upgrade-preview", projectID, agentID, pluginID, target],
        queryFn: () => previewPluginUpgrade(projectID, agentID, pluginID, target ?? ""),
        enabled: open && !!plugin && !!target,
        refetchOnWindowFocus: false,
        retry: false,
    });

    const upgrade = useMutation({
        mutationFn: (approve?: ScopeApproval) => upgradePlugin(projectID, agentID, pluginID, target ?? "", approve),
        onSuccess: (res) => {
            if (res.status !== "installed") {
                toast.error(installFailureHint(res) ?? `${res.plugin_id} ${res.version}: ${res.status}`);
                return;
            }
            toast.success(`${res.plugin_id}: ${res.from_version} → ${res.version}`);
            onUpgraded();
            onClose();
        },
        onError: (err) => {
            if (scopeChangeOf(err)) {
                // The host changed since the preview: show the new change.
                toast.warning("The change differs from the preview; review it again.");
                void preview.refetch();
                return;
            }
            toast.error(explainInstallError(err));
        },
    });

    return (
        <Dialog open={open} onOpenChange={(o) => !o && !upgrade.isPending && onClose()}>
            <DialogContent className="sm:max-w-2xl" data-testid="upgrade-plugin-dialog">
                <DialogHeader>
                    <DialogTitle>Change version of {plugin?.name}</DialogTitle>
                    <DialogDescription>
                        Installed: {plugin?.version}. Pick a marketplace version: a newer one upgrades, an older one rolls
                        back. The host keeps the capabilities it granted that the version still requests.
                    </DialogDescription>
                </DialogHeader>
                <VersionPicker
                    choices={choices}
                    installed={plugin?.version ?? ""}
                    value={target}
                    loading={versions.isLoading}
                    error={versions.error}
                    onRetry={versions.refetch}
                    onChange={setPicked}
                />
                <PreviewSection
                    preview={preview}
                    busy={upgrade.isPending}
                    onGo={(approve) => upgrade.mutate(approve)}
                />
            </DialogContent>
        </Dialog>
    );
}

function PreviewSection({
    preview,
    busy,
    onGo,
}: {
    preview: UseQueryResult<PluginUpgradePreview>;
    busy: boolean;
    onGo: (approve?: ScopeApproval) => void;
}) {
    if (preview.isPending && preview.fetchStatus === "idle") return null;
    if (!preview.data) {
        return (
            <StateView state="loading" what="the preview" error={preview.error} onRetry={preview.refetch} />
        );
    }
    return (
        <PreviewBody key={preview.data.scope_change.digest} preview={preview.data} busy={busy} onGo={onGo} />
    );
}

function VersionPicker({
    choices,
    installed,
    value,
    loading,
    error,
    onRetry,
    onChange,
}: {
    choices: string[];
    installed: string;
    value: string | null;
    loading: boolean;
    error: unknown;
    onRetry: () => unknown;
    onChange: (v: string) => void;
}) {
    if (loading || error) {
        return <StateView state="loading" what="versions" error={error} onRetry={onRetry} />;
    }
    if (choices.length === 0) {
        return <StateView state="empty" title="No marketplace versions" description="The marketplace lists no version of this plugin." />;
    }
    return (
        <Field label="Version">
            <OptionSelect
                data-testid="upgrade-version"
                value={value ?? ""}
                onChange={onChange}
                options={choices.map((v) => ({ value: v, label: v === installed ? `${v} (installed)` : v }))}
            />
        </Field>
    );
}

/** Why the preview says the upgrade cannot go ahead, if it cannot. */
function blocker(p: PluginUpgradePreview): string | null {
    if (!p.publisher.allowed) {
        return explainPublisher(p.publisher.code ?? "", p.publisher.key_id) ?? p.publisher.reason ?? "The publisher key is refused.";
    }
    if (!p.compatible) return p.incompatible?.reason ?? "This agent cannot run that version.";
    return null;
}

function PreviewBody({
    preview,
    busy,
    onGo,
}: {
    preview: PluginUpgradePreview;
    busy: boolean;
    onGo: (approve?: ScopeApproval) => void;
}) {
    const why = blocker(preview);
    const verb = DIRECTION[preview.direction];
    return (
        <div className="flex flex-col gap-3" data-testid="upgrade-preview" data-direction={preview.direction}>
            <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-medium">
                    {verb} {preview.from_version} → {preview.to_version}
                </span>
                <span className="text-text-secondary">signed by</span>
                <span className="font-mono text-xs">{preview.publisher.key_id}</span>
                <PublisherBadge status={preview.publisher.status} keyID={preview.publisher.key_id} />
            </div>
            {why && <Alert tone="danger">{why}</Alert>}
            <ApproveScopeChange
                change={preview.scope_change}
                needsApproval={preview.needs_approval}
                action={`${verb} to ${preview.to_version}`}
                busy={busy}
                disabled={!!why}
                onGo={onGo}
            />
        </div>
    );
}
