import { useTerminals, whyNoTerminal } from "@/terminal/terminals";

import FileBrowser from "./files/FileBrowser";
import { useHostContext } from "./HostContext";
import type { PluginUIProps } from "./plugins/registry";

// FilesTab is the file browser of the host. It fills the height it is given
// and scrolls inside.
export default function FilesTab({ projectID, agentID }: PluginUIProps) {
    const { host, role } = useHostContext();
    const { openShell } = useTerminals();
    return (
        <FileBrowser
            projectID={projectID}
            sessionHash={agentID}
            host={host}
            onOpenTerminal={
                whyNoTerminal(host, role)
                    ? undefined
                    : (initialCommand) => openShell({ projectID, host, initialCommand })
            }
        />
    );
}
