import { useState } from "react";

import { useAgentUpgradeMutation } from "./useAgentUpgrade";
import ConfirmDialog from "@/components/ConfirmDialog";
import RC1AgentNote from "../fleet/RC1AgentNote";
import { HostActionButton } from "./HostContext";
import { compareVersions } from "./plugins/pluginVersions";
import { useT } from "@/i18n";

// offered reports whether the agent would take latest: it refuses its own
// version and older ones, so that nobody can walk it back to a release with
// known bugs. A development build takes its own version again
// (checkUpgradeVersion in internal/agent).
function offered(current: string | undefined, latest: string): boolean {
    if (!current) return true;
    const c = compareVersions(latest, current);
    return c > 0 || (c === 0 && /-.*dev/.test(current));
}

// UpgradeAgentButton fires a server-driven self-upgrade against this
// host. It asks before the mutation runs because the
// agent will exit + restart — destructive in the systemd-level sense
// even though the binary is rolled back on rename failure. The
// button hides itself when there's no manifest to upgrade *to*
// (distributor disabled), or none that the agent would take.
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
    const t = useT();
    const [open, setOpen] = useState(false);
    const upgradeMu = useAgentUpgradeMutation(projectID, hostID, agentID ?? hostID);

    if (!latestVersion || !offered(currentVersion, latestVersion)) return null;

    return (
        <>
            <HostActionButton
                needs="hosts:upgrade"
                size="sm"
                onClick={() => setOpen(true)}
                loading={upgradeMu.isPending}
                data-testid="host-upgrade-button"
            >
                {t("host:upgrade.do")}
            </HostActionButton>

            <ConfirmDialog
                open={open}
                onOpenChange={setOpen}
                title={t("host:upgrade.title", { version: latestVersion })}
                description={
                    <>
                        {t("host:upgrade.what")}
                        {t("common:space")}
                        {currentVersion ? t("host:upgrade.current", { version: currentVersion }) : t("host:upgrade.currentUnknown")}
                        <RC1AgentNote builds={[currentVersion]} />
                    </>
                }
                confirmLabel={t("host:upgrade.do")}
                onConfirm={() =>
                    upgradeMu.mutateAsync({ target_version: latestVersion, channel: "stable" })
                }
            />
        </>
    );
}
