// AgentUpgradeNotice explains that a view's plugin is held back from
// this agent because the agent is too old to run it, and offers the
// agent upgrade (#463).

import { useQuery } from "@tanstack/react-query";

import Mono from "../../../../components/Mono";
import { listInstallPlatforms, type PluginHold } from "../../../../lib/api";
import { qk } from "../../../../lib/queryKeys";
import { UpgradeAgentButton } from "../../UpgradeAgentButton";
import { Alert } from "@/components/ui/alert";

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
                hold.needs_agent_upgrade
                    ? `${feature} needs a newer agent`
                    : `${feature} cannot run on this agent`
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
            The server holds <Mono>{pluginID}</Mono> v{hold.version} back from this agent: {hold.reason}.{" "}
            {hold.needs_agent_upgrade &&
                `Upgrade the agent${latest ? ` to ${latest}` : ""}; the plugin is installed when it reconnects.`}
        </Alert>
    );
}
