import { startBulkAgentUpgrade } from "@/lib/api";

import { useAgentUpgradeSummary } from "../agentUpgrades";
import RC1AgentNote from "../RC1AgentNote";
import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// BulkUpgradeDialog upgrades the agents of many hosts to the latest
// published build (#502).
export default function BulkUpgradeDialog(props: BulkDialogProps) {
    const t = useT();
    const { data: summary } = useAgentUpgradeSummary(props.projectID);
    const latest = summary?.latest_agent_version || undefined;
    return (
        <BulkStartDialog
            {...props}
            title={(count) => t("hosts:bulk.upgrade.title", { count })}
            submit={(count) => t("hosts:bulk.upgrade.submit", { count })}
            description={
                latest ? (
                    <Trans
                        k="hosts:bulk.upgrade.target"
                        values={{ version: latest }}
                        parts={{ version: <span className="font-mono" /> }}
                    />
                ) : (
                    t("hosts:bulk.upgrade.targetLatest")
                )
            }
            confirm={{
                disturbs: true,
                title: (count) => t("hosts:bulk.upgrade.question", { count }),
                label: t("hosts:upgrades.do"),
                description: (
                    <>
                        {t("hosts:upgrades.steps")}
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
