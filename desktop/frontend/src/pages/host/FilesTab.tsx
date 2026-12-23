import { useState } from "react";
import { useSearchParams } from "react-router-dom";

import { useOnValueChange } from "@/lib/useOnValueChange";
import { cdCommand, rememberedShell } from "@/lib/terminalShells";
import { useTerminals, whyNoTerminal } from "@/terminal/terminals";

import FileBrowser from "./files/FileBrowser";
import { useHostContext } from "./HostContext";
import type { PluginUIProps } from "./plugins/registry";

// FilesTab is the file browser of the host. It fills the height it is given
// and scrolls inside. ?file= opens it at a file.
export default function FilesTab({ projectID, agentID, active }: PluginUIProps) {
    const { host, access } = useHostContext();
    const { openShell } = useTerminals();
    const [params] = useSearchParams();
    const asked = active ? (params.get("file") ?? "") : "";
    const [at, setAt] = useState({ file: asked, n: 0 });
    // Another view has no ?file=; the browser stays where it was.
    useOnValueChange(asked, (file) => file && setAt((prev) => ({ file, n: prev.n + 1 })));
    return (
        <FileBrowser
            key={at.n}
            file={at.file || undefined}
            projectID={projectID}
            sessionHash={agentID}
            host={host}
            active={active}
            canWrite={access.can("files:write")}
            canDelete={access.can("files:delete")}
            onOpenTerminal={
                whyNoTerminal(host, access)
                    ? undefined
                    : (dir) => {
                          const shell = rememberedShell(host.id);
                          openShell({ projectID, host, shell, initialCommand: cdCommand(dir, host.os, shell) });
                      }
            }
        />
    );
}
