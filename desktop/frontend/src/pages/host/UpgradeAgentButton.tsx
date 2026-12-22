import { useState } from "react";


import { useAgentUpgradeMutation } from "./useAgentUpgrade";
import ConfirmDialog from "@/components/ConfirmDialog";
import { HostActionButton } from "./HostContext";

// UpgradeAgentButton fires a server-driven self-upgrade against this
// host. It asks before the mutation runs because the
// agent will exit + restart — destructive in the systemd-level sense
// even though the binary is rolled back on rename failure. The
// button hides itself when there's no manifest to upgrade *to*
// (distributor disabled), keeping the row uncluttered for self-
// hosted setups that don't ship releases.
//
// Lives outside pills.tsx (its sibling, holding BuildVersionValue +
// other purely-presentational helpers) because this component owns
// state — useAgentUpgradeMutation — and the dialog. Mixing stateful
// components into pills.tsx would erode that file's "no hooks, no
// state" invariant.
export function UpgradeAgentButton({
    projectID,
    hostID,
    agentID,
    currentVersion,
    latestVersion,
}: {
    projectID: string;
    hostID: string;
    /** The host's agent id; the upgrade endpoint is keyed by it. */
    agentID?: string;
    currentVersion: string | undefined;
    latestVersion: string | undefined;
}) {
    const [open, setOpen] = useState(false);
    const upgradeMu = useAgentUpgradeMutation(projectID, hostID, agentID ?? hostID);

    if (!latestVersion) return null;
    const isCurrent = currentVersion === latestVersion;

    return (
        <>
            <HostActionButton
                needs="hosts:upgrade"
                size="sm"
                variant={isCurrent ? "outline" : "default"}
                onClick={() => setOpen(true)}
                loading={upgradeMu.isPending}
                data-testid="host-upgrade-button"
            >
                {isCurrent ? "Reinstall" : "Upgrade"}
            </HostActionButton>

            <ConfirmDialog
                open={open}
                onOpenChange={setOpen}
                title={isCurrent ? `Reinstall agent ${latestVersion}?` : `Upgrade agent to ${latestVersion}?`}
                description={`The host's agent will fetch the signed manifest, verify the Ed25519 signature, atomically replace its binary, and exit with code 75 so the supervisor restarts it under the new build. ${
                    currentVersion ? `Currently running ${currentVersion}.` : "Current build version unknown."
                }`}
                confirmLabel={isCurrent ? "Reinstall" : "Upgrade"}
                onConfirm={() =>
                    upgradeMu.mutateAsync({ target_version: latestVersion, channel: "stable" })
                }
            />
        </>
    );
}
