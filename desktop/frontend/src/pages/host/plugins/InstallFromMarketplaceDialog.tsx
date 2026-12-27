import { useState } from "react";

import { useResetOnOpen } from "@/lib/useOnValueChange";
import { useMutation } from "@tanstack/react-query";

import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";

import {
    type ScopeApproval,
    type ScopeChange,
    installFromMarketplace,
} from "../../../lib/api/agents/plugins";
import ApproveScopeChange from "./ApproveScopeChange";
import { InstallingView } from "./InstallProgressView";
import { explainInstallError, scopeChangeOf } from "@/pages/host/plugins/installErrors";
import type { MarketplacePlugin } from "../../../lib/api/marketplace";
import ConfirmMarketplacePlugin, { type MarketplaceApproval } from "./ConfirmMarketplacePlugin";
import { MarketplacePicker } from "./MarketplacePicker";
import { useStartedTask } from "./useStartedTask";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";

interface InstallVars extends MarketplaceApproval {
    pluginID: string;
    version: string;
    approve?: ScopeApproval;
}

interface Props {
    open: boolean;
    projectID: string;
    /** The host's agent_id (cert SAN). NOT the host row UUID — the
     *  per-agent install endpoint keys on this. */
    agentID: string;
    onClose: () => void;
}

// Installs a plugin from the marketplace: pick it, confirm its capabilities in a dialog of
// its own, and go to the task that installs it.
export default function InstallFromMarketplaceDialog({
    open,
    projectID,
    agentID,
    onClose,
}: Props) {
    const t = useT();
    const [picked, setPicked] = useState<MarketplacePlugin | null>(null);
    const { started, refused } = useStartedTask(open, onClose);
    // An install over the installed plugin that widens its scope
    // waits here for approval (#475).
    const [pending, setPending] = useState<{ change: ScopeChange; vars: InstallVars } | null>(null);

    const install = useMutation({
        mutationFn: (vars: InstallVars) =>
            installFromMarketplace(projectID, agentID, {
                pluginID: vars.pluginID,
                version: vars.version,
                buildSHA256: vars.buildSHA256,
                grantedCapabilities: vars.granted,
                approve: vars.approve,
            }),
        onSuccess: started,
        onError: (err, vars) => {
            if (refused(err)) return;
            setPicked(null);
            const change = scopeChangeOf(err);
            setPending(change ? { change, vars } : null);
        },
    });

    // Reset the picker on every reopen — re-using state across opens
    // would surprise an operator who closed mid-flow then reopened.
    useResetOnOpen(open, () => {
        setPicked(null);
        setPending(null);
        install.reset();
    });

    return (
        <>
            <Dialog
                open={open}
                onOpenChange={(next) => !next && onClose()}
            >
                <DialogContent className="max-w-2xl">
                    <DialogHeader>
                        <DialogTitle>{t("plugins:install.market.title")}</DialogTitle>
                        <DialogDescription>
                            {t("plugins:install.market.description")}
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
                            onGo={(approve) => install.mutate({ ...pending.vars, approve })}
                        />
                    ) : (
                        <>
                            {install.isError && (
                                <Alert tone="danger">{explainInstallError(install.error)}</Alert>
                            )}
                            <MarketplacePicker open={open} onPick={(p) => {
                                    install.reset();
                                    setPicked(p);
                                }} />
                        </>
                    )}
                </DialogContent>
            </Dialog>

            {picked && (
                <ConfirmMarketplacePlugin
                    picked={picked}
                    onCancel={() => setPicked(null)}
                    onApprove={(approval) =>
                        install.mutate({ pluginID: picked.plugin_id, version: picked.version, ...approval })
                    }
                />
            )}
        </>
    );
}

