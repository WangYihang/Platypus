import StateView from "@/components/StateView";
import { useT } from "@/i18n";

import { useHostContext } from "../HostContext";
import { InstallGuide } from "../RequiresPlugins";
import type { PluginUIProps } from "../plugins/registry";
import { SystemLogs } from "../plugins/sys-journald-linux/Logs";

// SystemLog is the log of the operating system, or what stands in its place
// while it cannot be read.
export default function SystemLog(props: PluginUIProps & { kernel?: boolean }) {
    const t = useT();
    const { live, installed } = useHostContext();
    if (!live) return <StateView state="empty" title={t("logs:source.offline")} description={t("logs:source.offlineHint")} />;
    if (installed && !installed.has(props.pluginID)) {
        return <InstallGuide projectID={props.projectID} agentID={props.agentID} missingIDs={[props.pluginID]} />;
    }
    return <SystemLogs {...props} />;
}
