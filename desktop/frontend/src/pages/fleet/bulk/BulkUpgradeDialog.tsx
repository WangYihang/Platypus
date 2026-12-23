import { startBulkAgentUpgrade } from "@/lib/api";

import { UPGRADE_STEPS, useAgentUpgradeSummary } from "../agentUpgrades";
import RC1AgentNote from "../RC1AgentNote";
import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";

// BulkUpgradeDialog upgrades the agents of many hosts to the latest
// published build (#502).
export default function BulkUpgradeDialog(props: BulkDialogProps) {
    const { data: summary } = useAgentUpgradeSummary(props.projectID);
    const latest = summary?.latest_agent_version || undefined;
    return (
        <BulkStartDialog
            {...props}
            verb="Upgrade agents"
            description={
                <>
                    Target version: {latest ? <span className="font-mono">{latest}</span> : "the latest published build"}.
                </>
            }
            confirm={{
                label: "Upgrade",
                description: (
                    <>
                        {UPGRADE_STEPS}
                        <RC1AgentNote builds={(summary?.hosts ?? []).map((h) => h.build_version)} />
                    </>
                ),
            }}
            start={(agentIDs) =>
                startBulkAgentUpgrade(props.projectID, {
                    agent_ids: agentIDs,
                    selector: props.selector || undefined,
                    target_version: latest,
                    channel: "stable",
                })
            }
            data-testid="bulk-upgrade-dialog"
        />
    );
}
