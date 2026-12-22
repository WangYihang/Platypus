import { useState } from "react";

import { useResetOnOpen } from "@/lib/useOnValueChange";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";

import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";

import CapabilityConfirmDialog from "../../../components/CapabilityConfirmDialog";
import {
    InstallResult,
    type ScopeApproval,
    type ScopeChange,
    installFromMarketplace,
} from "../../../lib/api/agents/plugins";
import ApproveScopeChange from "./ApproveScopeChange";
import { InstallingView, InstallResultView } from "./InstallProgressView";
import { explainInstallError, scopeChangeOf } from "@/pages/host/plugins/installErrors";
import type { MarketplacePlugin } from "../../../lib/api/marketplace";
import { MarketplacePicker, pickedDeclared } from "./MarketplacePicker";
import { Alert } from "@/components/ui/alert";

interface InstallVars {
    pluginID: string;
    version: string;
    granted: string[];
    approve?: ScopeApproval;
}

interface Props {
    open: boolean;
    projectID: string;
    /** The host's agent_id (cert SAN). NOT the host row UUID — the
     *  per-agent install endpoint keys on this. */
    agentID: string;
    onClose: () => void;
    /** Called once after a plugin is successfully installed so the
     *  parent can invalidate its plugin list. */
    onInstalled: (pluginID: string) => void;
}

// InstallFromMarketplaceDialog drives the three phases of an
// install-from-catalog click:
//
//   1. PICK     — search/browse the marketplace catalog, click a row
//   2. CONFIRM  — CapabilityConfirmDialog shows the plugin's declared
//                 caps; operator ticks the ones to grant
//   3. PROGRESS — install fires; phases stream back; we render
//                 verify_sig → extract → load → installed/failed
//
// The dialog is the user's only point of contact for the whole flow,
// even though phase 2 is a separate Radix Dialog stacked on top.
export default function InstallFromMarketplaceDialog({
    open,
    projectID,
    agentID,
    onClose,
    onInstalled,
}: Props) {
    const [picked, setPicked] = useState<MarketplacePlugin | null>(null);
    const [installResult, setInstallResult] = useState<InstallResult | null>(null);
    // An install over the installed plugin that widens its scope
    // waits here for approval (#475).
    const [pending, setPending] = useState<{ change: ScopeChange; vars: InstallVars } | null>(null);

    const install = useMutation({
        mutationFn: (vars: InstallVars) =>
            installFromMarketplace(projectID, agentID, {
                pluginID: vars.pluginID,
                version: vars.version,
                grantedCapabilities: vars.granted,
                approve: vars.approve,
            }),
        onSuccess: (res) => {
            setPending(null);
            setInstallResult(res);
            // Close the cap dialog so the operator sees the progress
            // in the outer dialog (we do the close by clearing
            // `picked`); fire onInstalled on the happy path so the
            // parent refetches its list.
            setPicked(null);
            if (res.status === "installed") {
                toast.success(`Installed ${res.plugin_id}`);
                onInstalled(res.plugin_id);
            }
        },
        onError: (err, vars) => {
            setPicked(null);
            const change = scopeChangeOf(err);
            setPending(change ? { change, vars } : null);
        },
    });

    // Reset the picker on every reopen — re-using state across opens
    // would surprise an operator who closed mid-flow then reopened.
    useResetOnOpen(open, () => {
        setPicked(null);
        setInstallResult(null);
        setPending(null);
    });

    return (
        <>
            <Dialog
                open={open}
                onOpenChange={(next) => {
                    if (next) return;
                    install.reset();
                    onClose();
                }}
            >
                <DialogContent className="max-w-2xl">
                    <DialogHeader>
                        <DialogTitle>Install from Marketplace</DialogTitle>
                        <DialogDescription>
                            Pick a plugin to install on this agent. The next
                            step asks you to authorise its capabilities.
                        </DialogDescription>
                    </DialogHeader>

                    {installResult ? (
                        <InstallResultView
                            result={installResult}
                            onClose={onClose}
                            onReset={() => setInstallResult(null)}
                        />
                    ) : install.isPending ? (
                        <InstallingView>Installing — verifying signature, extracting, loading…</InstallingView>
                    ) : pending ? (
                        <ApproveScopeChange
                            key={pending.change.digest}
                            change={pending.change}
                            needsApproval
                            action="Approve and install"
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

            <CapabilityConfirmDialog
                open={picked !== null}
                onOpenChange={(next) => {
                    if (!next) setPicked(null);
                }}
                pluginID={picked?.plugin_id ?? ""}
                pluginVersion={picked?.version ?? ""}
                pluginName={picked?.name ?? ""}
                declared={pickedDeclared(picked)}
                onApprove={(granted) => {
                    if (!picked) return;
                    install.mutate({
                        pluginID: picked.plugin_id,
                        version: picked.version,
                        granted,
                    });
                }}
            />
        </>
    );
}

