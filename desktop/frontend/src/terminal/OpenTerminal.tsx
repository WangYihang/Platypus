import { Suspense } from "react";

import { lazyPart } from "@/components/lazyPart";
import { useHost } from "@/lib/queries/hosts";
import { CONNECTION_LOST, CONNECTION_MOVED, UNATTENDED } from "@/lib/terminalClose";
import Terminal from "@/pages/Terminal";
import { waitsFor } from "@/preparation/state";
import { usePreparation } from "@/preparation/usePreparation";
import { withTexts } from "@/i18n";

import { reportTerminalEnd } from "./reportTerminalEnd";
import { type Over, type ShellEntry, useTerminals } from "./terminals";

// Seldom needed.
const Waiting = lazyPart(withTexts(() => import("./Waiting"), "prepare"));

/** Whether the tab of a terminal that closed with this reason stays: nobody asked for
 *  the end, and the way to a new terminal is only to wait. */
const staysAs = (reason?: string): Over | undefined =>
    reason?.includes(CONNECTION_MOVED) ? "restarted" : reason === CONNECTION_LOST ? "lost" : reason === UNATTENDED ? "unattended" : undefined;

/** The terminal of one tab. */
export default function OpenTerminal({ shell, focus }: { shell: ShellEntry; focus: number }) {
    const { closeShell, endShell, setStartedShell } = useTerminals();
    const { data: host = shell.host } = useHost(shell.projectID, shell.host.id);
    const { data: preparation, isPending } = usePreparation(host);
    // Until it is read the list of hosts says that plugins are being installed.
    const waits = !shell.attach && (waitsFor(preparation, "terminal") || (isPending && host.preparing?.state === "running" && host.preparing.kind === "first"));
    return (
        <div className="relative size-full">
            <Terminal
                shellId={shell.id}
                projectID={shell.projectID}
                sessionHash={shell.host.agent_id ?? ""}
                host={shell.host.hostname ?? shell.label}
                shell={shell.shell}
                container={shell.container?.id}
                attach={shell.attach}
                focus={focus}
                waits={waits}
                onShellStarted={(started) => setStartedShell(shell.id, started)}
                onNotOpened={() => endShell(shell.id, "notOpened")}
                onClose={(reason) => {
                    const over = staysAs(reason);
                    if (over) return endShell(shell.id, over);
                    // The tab closes with the session, taking the terminal's
                    // last line with it; a toast says why when nobody asked for it.
                    reportTerminalEnd(reason, shell);
                    closeShell(shell.id);
                }}
            />
            {waits && (
                <Suspense>
                    <Waiting />
                </Suspense>
            )}
        </div>
    );
}
