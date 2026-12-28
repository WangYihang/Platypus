import { useState } from "react";

import { useMutation } from "@tanstack/react-query";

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
import { type ScopeApproval, type ScopeChange, installFromFiles } from "@/lib/api/agents/plugins";
import { useResetOnOpen } from "@/lib/useOnValueChange";

import { InstallingView } from "./InstallProgressView";
import { PluginFilesPicker, readPluginBuild, usePluginFiles } from "./PluginFilesPicker";
import ApproveScopeChange from "./ApproveScopeChange";
import { explainInstallError, scopeChangeOf } from "./installErrors";
import { Alert } from "@/components/ui/alert";
import { useStartedTask } from "./useStartedTask";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    projectID: string;
    /** The host's agent_id, as for InstallFromMarketplaceDialog. */
    agentID: string;
    onClose: () => void;
}

// Installs a plugin from files: pick them, confirm the capabilities, go to the task that installs it.
// The server reads the manifest. The public key is not in that, so the operator picks the
// .pub that `plugin keygen` wrote.
export default function InstallFromFilesDialog({
    open,
    projectID,
    agentID,
    onClose,
}: Props) {
    const t = useT();
    const picked = usePluginFiles(open);
    const { info } = picked;
    const [confirming, setConfirming] = useState(false);
    const { started, refused } = useStartedTask(open, onClose);
    const [installError, setInstallError] = useState<string | null>(null);
    // An install over the installed plugin that widens its scope
    // waits here for approval (#475).
    const [pending, setPending] = useState<{ change: ScopeChange; granted: string[] } | null>(null);

    useResetOnOpen(open, () => {
        picked.reset();
        setConfirming(false);
        setInstallError(null);
        setPending(null);
    });

    const install = useMutation({
        mutationFn: async (vars: { granted: string[]; approve?: ScopeApproval }) =>
            installFromFiles(projectID, agentID, {
                ...(await readPluginBuild(picked.files, info!, vars.granted)),
                approve: vars.approve,
            }),
        onSuccess: started,
        onError: (err, vars) => {
            if (refused(err)) return;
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
                    {install.isPending ? (
                        <InstallingView />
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

            {info && (
                <CapabilityConfirmDialog
                    open={confirming}
                    onOpenChange={(next) => !next && setConfirming(false)}
                    pluginID={info.plugin_id}
                    pluginVersion={info.version}
                    pluginName={info.name}
                    description={info.description}
                    translations={info.translations}
                    declared={info.capabilities}
                    secretFields={info.secret_fields}
                    onApprove={(granted) => install.mutate({ granted })}
                />
            )}
        </>
    );
}
