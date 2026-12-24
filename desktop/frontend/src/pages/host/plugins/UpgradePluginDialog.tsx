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
import { nameOf } from "@/lib/nouns";
import { useResetOnOpen } from "@/lib/useOnValueChange";

import ApproveScopeChange from "./ApproveScopeChange";
import PublisherBadge from "./PublisherBadge";
import { explainInstallError, explainPublisher, installFailureHint, isBuildChanged, scopeChangeOf } from "./installErrors";
import { compareVersions, updateKey } from "./pluginVersions";
import StateView from "@/components/StateView";
import OptionSelect from "@/components/OptionSelect";
import Field from "@/components/Field";
import { Alert } from "@/components/ui/alert";
import { type T, useT } from "@/i18n";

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


const LISTED = { description: "plugins:upgrade.description", none: "plugins:upgrade.none", noneWhy: "plugins:upgrade.noneWhy" } as const;
const OWN = { description: "plugins:upgrade.ownDescription", none: "plugins:upgrade.ownNone", noneWhy: "plugins:upgrade.ownNoneWhy" } as const;

// useVersions are the versions to choose from, newest first. Of a plugin that comes with
// the server there is only the one that the server has.
function useVersions(plugin: InstalledPlugin | null, latest?: string) {
    const own = plugin?.publisher_status === "system";
    const versions = useQuery({
        queryKey: ["marketplace", "versions", plugin?.id],
        queryFn: () => pluginVersions(plugin?.id ?? ""),
        enabled: !!plugin && !own,
        refetchOnWindowFocus: false,
    });
    const choices = useMemo(
        () => (own ? [latest ?? []].flat() : (versions.data ?? []).map((v) => v.version).sort((a, b) => compareVersions(b, a))),
        [own, latest, versions.data],
    );
    return { versions, choices, texts: own ? OWN : LISTED };
}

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
    const t = useT();
    const [picked, setPicked] = useState<string | null>(null);
    useResetOnOpen(open, () => setPicked(null));
    const pluginID = plugin?.id ?? "";
    const { versions, choices, texts } = useVersions(open ? plugin : null, latest);
    const target = picked ?? latest ?? choices.find((v) => v !== plugin?.version) ?? null;

    const preview = useQuery({
        queryKey: ["plugin-upgrade-preview", projectID, agentID, pluginID, target],
        queryFn: () => previewPluginUpgrade(projectID, agentID, pluginID, target ?? ""),
        enabled: open && !!plugin && !!target,
        refetchOnWindowFocus: false,
        retry: false,
    });

    const upgrade = useMutation({
        mutationFn: ({ shown, approve }: { shown: PluginUpgradePreview; approve?: ScopeApproval }) =>
            upgradePlugin(projectID, agentID, pluginID, shown.to_version, shown.build_sha256, approve),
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
            const otherFiles = isBuildChanged(err);
            if (otherFiles || scopeChangeOf(err)) {
                // The host or the files changed since the preview: show the new change.
                toast.warning(otherFiles ? explainInstallError(err) : t("plugins:upgrade.changed"));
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
                    <DialogTitle>{t("plugins:upgrade.title", { plugin: plugin?.name ?? "" })}</DialogTitle>
                    <DialogDescription>
                        {t(texts.description, { version: plugin?.version ?? "" })}
                    </DialogDescription>
                </DialogHeader>
                <VersionPicker
                    choices={choices}
                    texts={texts}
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
                    onGo={(shown, approve) => upgrade.mutate({ shown, approve })}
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
    onGo: (shown: PluginUpgradePreview, approve?: ScopeApproval) => void;
}) {
    const t = useT();
    if (preview.isPending && preview.fetchStatus === "idle") return null;
    if (!preview.data) {
        return (
            <StateView state="loading" what={t("plugins:upgrade.preview")} error={preview.error} onRetry={preview.refetch} />
        );
    }
    const shown = preview.data;
    return (
        <PreviewBody
            key={`${shown.scope_change.digest}:${shown.build_sha256}`}
            preview={shown}
            busy={busy}
            onGo={(approve) => onGo(shown, approve)}
        />
    );
}

function VersionPicker({
    choices,
    texts,
    installed,
    value,
    loading,
    error,
    onRetry,
    onChange,
}: {
    choices: string[];
    texts: typeof LISTED | typeof OWN;
    installed: string;
    value: string | null;
    loading: boolean;
    error: unknown;
    onRetry: () => unknown;
    onChange: (v: string) => void;
}) {
    const t = useT();
    if (loading || error) {
        return <StateView state="loading" what={nameOf(t, "version")} error={error} onRetry={onRetry} />;
    }
    if (choices.length === 0) {
        return <StateView state="empty" title={t(texts.none)} description={t(texts.noneWhy)} />;
    }
    return (
        <Field label={t("plugins:version")}>
            <OptionSelect
                data-testid="upgrade-version"
                value={value ?? ""}
                onChange={onChange}
                options={choices.map((v) => ({ value: v, label: v === installed ? t("plugins:upgrade.installed", { version: v }) : v }))}
            />
        </Field>
    );
}

/** Why the preview says the upgrade cannot go ahead, if it cannot. */
function blocker(t: T, p: PluginUpgradePreview): string | null {
    if (!p.publisher.allowed) {
        return explainPublisher(p.publisher.code ?? "", p.publisher.key_id) ?? p.publisher.reason ?? t("plugins:upgrade.refused");
    }
    if (!p.compatible) return p.incompatible?.reason ?? t("plugins:upgrade.incompatible");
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
    const t = useT();
    const why = blocker(t, preview);
    return (
        <div className="flex flex-col gap-3" data-testid="upgrade-preview" data-direction={preview.direction}>
            <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-medium">
                    {t(`plugins:upgrade.versions.${preview.direction}`, { from: preview.from_version, to: preview.to_version })}
                </span>
                <span className="text-text-secondary">{t("plugins:upgrade.signedBy")}</span>
                <span className="font-mono text-xs">{preview.publisher.key_id}</span>
                <PublisherBadge status={preview.publisher.status} keyID={preview.publisher.key_id} />
            </div>
            {why && <Alert tone="danger">{why}</Alert>}
            <ApproveScopeChange
                change={preview.scope_change}
                needsApproval={preview.needs_approval}
                action={t(`plugins:upgrade.go.${preview.direction}`, { version: preview.to_version })}
                busy={busy}
                disabled={!!why}
                onGo={onGo}
            />
        </div>
    );
}
