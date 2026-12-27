// AgentUpgradeNotice explains that a view's plugin is held back from
// this agent because the agent is too old to run it, and offers the
// agent upgrade (#463).

import Mono from "../../../../components/Mono";
import type { PluginHold } from "../../../../lib/api";
import { UpgradeAgentButton } from "../../UpgradeAgentButton";
import { useLatestAgent } from "../../useLatestAgent";
import { Alert } from "@/components/ui/alert";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

export default function AgentUpgradeNotice({
    feature,
    pluginID,
    hold,
    projectID,
    hostID,
    agentID,
    agentVersion,
    platform,
    advice,
}: {
    /** The view that does not work, e.g. "Environment". */
    feature: string;
    pluginID: string;
    /** Why the server holds the plugin back; without it the server refused to
     *  ask this agent, as it is too old. */
    hold?: PluginHold;
    projectID: string;
    hostID: string;
    agentID?: string;
    agentVersion?: string;
    /** The host's "os/arch". */
    platform?: string;
    /** What to do, if not that the plugin is installed after the upgrade. */
    advice?: string;
}) {
    const t = useT();
    const upgrade = !hold || hold.needs_agent_upgrade;
    const { latest, missing } = useLatestAgent(platform, upgrade);
    return (
        <Alert
            tone="warning"
            data-testid={`agent-upgrade-notice-${pluginID}`}
            title={
                t(upgrade ? "system:shared.heldBack.needsNewer" : "system:shared.heldBack.cannotRun", { feature })
            }
            action={
                upgrade &&
                !missing && (
                    <UpgradeAgentButton
                        projectID={projectID}
                        hostID={hostID}
                        agentID={agentID}
                        currentVersion={agentVersion}
                        latestVersion={latest}
                    />
                )
            }
        >
            {hold && (
                <>
                    <Trans
                        k="system:shared.heldBack.why"
                        values={{ plugin: pluginID, version: hold.version, reason: hold.reason }}
                        parts={{ plugin: <Mono>{pluginID}</Mono> }}
                    />
                    {t("common:space")}
                </>
            )}
            {upgrade &&
                (missing
                    ? t("system:shared.heldBack.noAgent", { version: latest!, platform: platform! })
                    : advice ?? (latest ? t("system:shared.heldBack.upgradeTo", { version: latest }) : t("system:shared.heldBack.upgrade")))}
        </Alert>
    );
}
