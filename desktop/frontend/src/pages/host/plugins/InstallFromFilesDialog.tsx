import { useState } from "react";

import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import CapabilityConfirmDialog from "@/components/CapabilityConfirmDialog";
import { space } from "@/layout/theme";
import { InstallResult, type ScopeApproval, type ScopeChange, installFromFiles } from "@/lib/api/agents/plugins";
import { useResetOnOpen } from "@/lib/useOnValueChange";

import { InstallingView, InstallResultView } from "./InstallProgressView";
import { PluginFilesPicker, readPluginBuild, usePluginFiles } from "./PluginFilesPicker";
import ApproveScopeChange from "./ApproveScopeChange";
import { explainInstallError, installFailureHint, scopeChangeOf } from "./installErrors";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    projectID: string;
    /** The host's agent_id, as for InstallFromMarketplaceDialog. */
    agentID: string;
    onClose: () => void;
    onInstalled: (pluginID: string) => void;
}

// InstallFromFilesDialog installs a plugin the operator built and
// signed themselves (#509):
//
//   1. PICK     — choose or drop plugin.yaml, the .wasm, its .minisig
//                 and the publisher's .pub; the server reads the
//                 manifest (no YAML parser here) and the dialog shows
//                 the id, version, publisher key id and capabilities
//   2. CONFIRM  — CapabilityConfirmDialog, as for the marketplace
//   3. PROGRESS — the inline install route; the agent verifies the
//                 signature and pins the public key to its key id
//
// The public key is not in the manifest (signature.key_id only names
// it), so the operator picks the .pub that `plugin keygen` wrote.
export default function InstallFromFilesDialog({
    open,
    projectID,
    agentID,
    onClose,
    onInstalled,
}: Props) {
    const t = useT();
    const picked = usePluginFiles(open);
    const { info } = picked;
    const [confirming, setConfirming] = useState(false);
    const [result, setResult] = useState<InstallResult | null>(null);
    const [installError, setInstallError] = useState<string | null>(null);
    // An install over the installed plugin that widens its scope
    // waits here for approval (#475).
    const [pending, setPending] = useState<{ change: ScopeChange; granted: string[] } | null>(null);

    useResetOnOpen(open, () => {
        picked.reset();
        setConfirming(false);
        setResult(null);
        setInstallError(null);
        setPending(null);
    });

    const install = useMutation({
        mutationFn: async (vars: { granted: string[]; approve?: ScopeApproval }) =>
            installFromFiles(projectID, agentID, {
                ...(await readPluginBuild(picked.files, info!, vars.granted)),
                approve: vars.approve,
            }),
        onSuccess: (res) => {
            setConfirming(false);
            setPending(null);
            setResult(res);
            if (res.status === "installed") {
                toast.success(t("plugins:install.done", { plugin: res.plugin_id }));
                onInstalled(res.plugin_id);
            }
        },
        onError: (err, vars) => {
            setConfirming(false);
            const change = scopeChangeOf(err);
            setPending(change ? { change, granted: vars.granted } : null);
            if (change) return;
            const msg = explainInstallError(err);
            setInstallError(msg);
        },
    });

    const addFiles = (files: File[]) => {
        picked.add(files);
        setInstallError(null);
    };

    return (
        <>
            <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
                <DialogContent className="max-w-2xl">
                    <DialogHeader>
                        <DialogTitle>{t("plugins:install.files.title")}</DialogTitle>
                        <DialogDescription>
                            {t("plugins:install.files.description")}
                        </DialogDescription>
                    </DialogHeader>
                    {result ? (
                        <InstallResultView
                            result={result}
                            hint={installFailureHint(result)}
                            onClose={onClose}
                            onReset={() => setResult(null)}
                        />
                    ) : install.isPending ? (
                        <InstallingView>{t("plugins:install.running")}</InstallingView>
                    ) : pending ? (
                        <ApproveScopeChange
                            key={pending.change.digest}
                            change={pending.change}
                            needsApproval
                            action={t("plugins:install.approve")}
                            onGo={(approve) => install.mutate({ granted: pending.granted, approve })}
                        />
                    ) : (
                        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                            <PluginFilesPicker state={{ ...picked, add: addFiles }} />
                            {installError && <Alert tone="danger">{installError}</Alert>}
                            <DialogFooter>
                                <Button variant="outline" onClick={onClose}>
                                    {t("common:actions.cancel")}
                                </Button>
                                <Button onClick={() => setConfirming(true)} disabled={!picked.ready}>
                                    {t("plugins:install.review")}
                                </Button>
                            </DialogFooter>
                        </div>
                    )}
                </DialogContent>
            </Dialog>

            <CapabilityConfirmDialog
                open={confirming && !!info}
                onOpenChange={(next) => !next && setConfirming(false)}
                pluginID={info?.plugin_id ?? ""}
                pluginVersion={info?.version ?? ""}
                pluginName={info?.name ?? ""}
                declared={info?.capabilities ?? []}
                onApprove={(granted) => install.mutate({ granted })}
            />
        </>
    );
}
