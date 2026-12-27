import { useState } from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import { HostActionButton } from "./HostContext";
import { OthersAtWork } from "./work/later";
import { compareVersions } from "./plugins/pluginVersions";
import { useT } from "@/i18n";
import { startBulkAgentUpgrade } from "@/lib/api";
import type { StillHere } from "@/components/useAction";
import { useOpenTask } from "@/pages/tasks/useOpenTask";

// offered reports whether the agent would take latest: it refuses its own
// version and older ones, so that nobody can walk it back to a release with
// known bugs. A development build takes its own version again
// (checkUpgradeVersion in internal/agent).
function offered(current: string | undefined, latest: string): boolean {
    if (!current) return true;
    const c = compareVersions(latest, current);
    return c > 0 || (c === 0 && /-.*dev/.test(current));
}

// Upgrades the agent of this host, after a question, as it restarts: a bulk task of one
// host, whose page it opens. Hidden when there is no release for it.
export function UpgradeAgentButton({
    projectID,
    hostID,
    agentID,
    currentVersion,
    latestVersion,
}: {
    projectID: string;
    hostID: string;
    /** The host's agent id; an upgrade names hosts by it. */
    agentID?: string;
    currentVersion: string | undefined;
    latestVersion: string | undefined;
}) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const openTask = useOpenTask();

    if (!latestVersion || !offered(currentVersion, latestVersion)) return null;

    async function start(here: StillHere) {
        const task = await startBulkAgentUpgrade(projectID, {
            agent_ids: [agentID ?? hostID],
            target_version: latestVersion,
            channel: "stable",
        });
        if (here()) openTask(task);
    }

    return (
        <>
            <HostActionButton
                needs="hosts:upgrade"
                size="sm"
                onClick={() => setOpen(true)}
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
                    </>
                }
                confirmLabel={t("host:upgrade.do")}
                onConfirm={start}
            >
                <OthersAtWork projectID={projectID} hostIDs={[hostID]} />
            </ConfirmDialog>
        </>
    );
}
