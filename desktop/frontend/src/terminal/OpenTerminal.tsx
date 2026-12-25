import Terminal from "@/pages/Terminal";

import { reportTerminalEnd } from "./reportTerminalEnd";
import { type ShellEntry, useTerminals } from "./terminals";

/** The terminal of one tab. */
export default function OpenTerminal({ shell, focus }: { shell: ShellEntry; focus: number }) {
    const { closeShell, setStartedShell } = useTerminals();
    return (
        <Terminal
            shellId={shell.id}
            projectID={shell.projectID}
            sessionHash={shell.host.agent_id ?? ""}
            host={shell.host.hostname ?? shell.label}
            shell={shell.shell}
            container={shell.container?.id}
            focus={focus}
            onShellStarted={(started) => setStartedShell(shell.id, started)}
            onClose={(reason) => {
                // The tab closes with the session, taking the terminal's
                // last line with it; a toast says why when nobody asked for it.
                reportTerminalEnd(reason, shell);
                closeShell(shell.id);
            }}
        />
    );
}
