import { toast } from "sonner";

import { hostName } from "@/lib/hostName";
import { ACCESS_ENDED, AGENT_RECONNECTED, LINK_LOST, shellFailure } from "@/lib/terminalClose";
import { DEFAULT_SHELL, rememberShell, rememberedShell, shellName } from "@/lib/terminalShells";

// Long enough to read: the terminal it explains is gone already.
const READ_MS = 20_000;

type Ended = { host: { id: string } & Parameters<typeof hostName>[0]; shell: string };

// reportTerminalEnd says in a toast why a terminal closed by itself: its
// tab, and with it the terminal's last line, is gone. Toasts about one
// host's link replace each other, as one break ends all its terminals.
export function reportTerminalEnd(reason: string | undefined, entry: Ended): void {
    reportShellFailure(reason, entry);
    const options = { id: `terminal-link:${entry.host.id}`, duration: READ_MS };
    const host = hostName(entry.host);
    if (reason?.includes(AGENT_RECONNECTED)) {
        toast.error(`Terminal closed: the agent on ${host} connected again`, {
            ...options,
            description:
                "Its new connection replaced the one this terminal used. If this repeats, two agents with the same identity are running: stop one of them, or enroll a copied machine again.",
        });
    } else if (reason?.includes(LINK_LOST)) {
        toast.error(`Terminal closed: the connection to ${host} was lost`, {
            ...options,
            description: "Open a new terminal once the host is online again.",
        });
    } else if (reason?.includes(ACCESS_ENDED)) {
        toast.error(`Terminal closed: your access to ${host} ended`, {
            ...options,
            description: "You were signed out, or may no longer open a terminal there. Sign in again, or ask an admin of the project.",
        });
    }
}

// reportShellFailure toasts when a terminal closed because its shell
// could not start (#500). A chosen shell has no fallback, so the usual
// cause is a host without it. A shell is remembered for its host only
// once it has started (setStartedShell in ./terminals), so the
// failing shell is the remembered one only when it came from that
// memory: then it is forgotten, or every visit to the host would
// open it and fail again.
function reportShellFailure(reason: string | undefined, entry: Ended): void {
    const failed = shellFailure(reason);
    if (failed === null) return;
    const forget = entry.shell !== DEFAULT_SHELL && rememberedShell(entry.host.id) === entry.shell;
    if (forget) rememberShell(entry.host.id, DEFAULT_SHELL);
    const which = entry.shell ? shellName(entry.shell) : "The default shell";
    const description = forget ? `${failed} · next terminal will use the host's default` : failed;
    toast.error(`${which} could not start on this host`, { description });
}
