import { useState } from "react";
import { useT } from "@/i18n";

import StateView from "@/components/StateView";
import ViewTabs from "@/components/ViewTabs";

import { useHostContext } from "../HostContext";
import { InstallGuide } from "../RequiresPlugins";
import type { PluginUIProps } from "../plugins/registry";
import { SystemLogs } from "../plugins/sys-journald-linux/Logs";
import HostLogsView from "./HostLogsView";

type Source = "system" | "agent";

// LogsTab is the host's own log, read from it live, and the log of its agent
// and plugins, which they forward to the server (#418).
export default function LogsTab(props: PluginUIProps) {
    const t = useT();
    const { live } = useHostContext();
    // Offline, only the forwarded log has something to show.
    const [source, setSource] = useState<Source>(live ? "system" : "agent");
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
            <ViewTabs
                value={source}
                onChange={setSource}
                options={[
                    { value: "system", label: t("logs:source.system") },
                    { value: "agent", label: t("logs:source.agent") },
                ]}
            />
            {source === "agent" ? (
                <HostLogsView projectID={props.projectID} hostID={props.hostID} active={props.active} />
            ) : (
                <SystemLog {...props} />
            )}
        </div>
    );
}

// SystemLog is the log of the operating system, or what stands in its place
// while it cannot be read.
export function SystemLog(props: PluginUIProps & { kernel?: boolean }) {
    const t = useT();
    const { live, installed } = useHostContext();
    if (!live) return <StateView state="empty" title={t("logs:source.offline")} description={t("logs:source.offlineHint")} />;
    if (installed && !installed.has(props.pluginID)) {
        return <InstallGuide projectID={props.projectID} agentID={props.agentID} missingIDs={[props.pluginID]} />;
    }
    return <SystemLogs {...props} />;
}
