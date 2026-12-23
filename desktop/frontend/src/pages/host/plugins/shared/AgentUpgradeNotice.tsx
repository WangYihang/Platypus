// AgentUpgradeNotice explains that a view's plugin is held back from
// this agent because the agent is too old to run it, and offers the
// agent upgrade (#463).

import { useQuery } from "@tanstack/react-query";

import Mono from "../../../../components/Mono";
import { listInstallPlatforms, type PluginHold } from "../../../../lib/api";
import { qk } from "../../../../lib/queryKeys";
import { UpgradeAgentButton } from "../../UpgradeAgentButton";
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
}: {
    /** The view that does not work, e.g. "Environment". */
    feature: string;
    pluginID: string;
    hold: PluginHold;
    projectID: string;
    hostID: string;
    agentID?: string;
    agentVersion?: string;
}) {
    const t = useT();
    const platforms = useQuery({
        queryKey: qk.installPlatforms(),
        queryFn: () => listInstallPlatforms(),
        staleTime: 5 * 60 * 1000,
        retry: false,
        enabled: hold.needs_agent_upgrade,
    });
    const latest = platforms.data?.version || undefined;
    return (
        <Alert
            tone="warning"
            data-testid={`agent-upgrade-notice-${pluginID}`}
            title={
                t(hold.needs_agent_upgrade ? "system:shared.heldBack.needsNewer" : "system:shared.heldBack.cannotRun", { feature })
            }
            action={
                hold.needs_agent_upgrade && (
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
            <Trans
                k="system:shared.heldBack.why"
                values={{ plugin: pluginID, version: hold.version, reason: hold.reason }}
                parts={{ plugin: <Mono>{pluginID}</Mono> }}
            />
            {t("common:space")}
            {hold.needs_agent_upgrade &&
                (latest ? t("system:shared.heldBack.upgradeTo", { version: latest }) : t("system:shared.heldBack.upgrade"))}
        </Alert>
    );
}
