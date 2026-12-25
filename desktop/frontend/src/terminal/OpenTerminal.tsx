import { Suspense } from "react";

import { lazyPart } from "@/components/lazyPart";
import { useHost } from "@/lib/queries/hosts";
import Terminal from "@/pages/Terminal";
import { waitsFor } from "@/preparation/state";
import { usePreparation } from "@/preparation/usePreparation";
import { withTexts } from "@/i18n";

import { reportTerminalEnd } from "./reportTerminalEnd";
import { type ShellEntry, useTerminals } from "./terminals";

// Seldom needed.
const Waiting = lazyPart(withTexts(() => import("./Waiting"), "prepare"));

/** The terminal of one tab. */
export default function OpenTerminal({ shell, focus }: { shell: ShellEntry; focus: number }) {
    const { closeShell, setStartedShell } = useTerminals();
    const { data: host = shell.host } = useHost(shell.projectID, shell.host.id);
    const { data: preparation, isPending } = usePreparation(host);
    // Until it is read the list of hosts says that plugins are being installed.
    const waits = waitsFor(preparation, "terminal") || (isPending && host.preparing?.state === "running" && host.preparing.kind === "first");
    return (
        <div className="relative size-full">
            <Terminal
                shellId={shell.id}
                projectID={shell.projectID}
                sessionHash={shell.host.agent_id ?? ""}
                host={shell.host.hostname ?? shell.label}
                shell={shell.shell}
                container={shell.container?.id}
                focus={focus}
                waits={waits}
                onShellStarted={(started) => setStartedShell(shell.id, started)}
                onClose={(reason) => {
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
