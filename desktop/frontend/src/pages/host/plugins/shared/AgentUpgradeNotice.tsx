// AgentUpgradeNotice explains that a view's plugin is held back from
// this agent because the agent is too old to run it, and offers the
// agent upgrade (#463).

import { useQuery } from "@tanstack/react-query";
import { AlertTriangle } from "lucide-react";

import Mono from "../../../../components/Mono";
import { font, palette, radius, space } from "../../../../layout/theme";
import { listInstallPlatforms, type PluginHold } from "../../../../lib/api";
import { qk } from "../../../../lib/queryKeys";
import { UpgradeAgentButton } from "../../UpgradeAgentButton";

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
        <div
            role="alert"
            data-testid={`agent-upgrade-notice-${pluginID}`}
            style={{
                display: "flex",
                gap: space[3],
                alignItems: "flex-start",
                padding: space[3],
                border: `1px solid ${palette.warning}`,
                borderRadius: radius.md,
                fontSize: font.size.xs,
                lineHeight: 1.5,
            }}
        >
            <AlertTriangle className="size-4 shrink-0" style={{ color: palette.warning, marginTop: 2 }} />
            <div style={{ display: "flex", flexDirection: "column", gap: space[1], flex: 1 }}>
                <span style={{ color: palette.textPrimary, fontWeight: 600 }}>
                    {hold.needs_agent_upgrade
                        ? `${feature} needs a newer agent`
                        : `${feature} cannot run on this agent`}
                </span>
                <span style={{ color: palette.textSecondary }}>
                    The server holds <Mono>{pluginID}</Mono> v{hold.version} back from this
                    agent: {hold.reason}.{" "}
                    {hold.needs_agent_upgrade &&
                        `Upgrade the agent${latest ? ` to ${latest}` : ""}; the plugin is installed when it reconnects.`}
                </span>
            </div>
            {hold.needs_agent_upgrade && (
                <UpgradeAgentButton
                    projectID={projectID}
                    hostID={hostID}
                    agentID={agentID}
                    currentVersion={agentVersion}
                    latestVersion={latest}
                />
            )}
        </div>
    );
}
