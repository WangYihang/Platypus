import { toast } from "sonner";

import { shellFailure } from "@/lib/terminalClose";
import { DEFAULT_SHELL, rememberShell, rememberedShell, shellName } from "@/lib/terminalShells";

// reportShellFailure toasts when a terminal closed because its shell
// could not start (#500). A chosen shell has no fallback, so the usual
// cause is a host without it. A shell is remembered for its host only
// once it has started (setStartedShell in ./terminals), so the
// failing shell is the remembered one only when it came from that
// memory: then it is forgotten, or every visit to the host would
// open it and fail again.
export function reportShellFailure(
    reason: string | undefined,
    entry: { host: { id: string }; shell: string },
): void {
    const failed = shellFailure(reason);
    if (failed === null) return;
    const forget = entry.shell !== DEFAULT_SHELL && rememberedShell(entry.host.id) === entry.shell;
    if (forget) rememberShell(entry.host.id, DEFAULT_SHELL);
    const which = entry.shell ? shellName(entry.shell) : "The default shell";
    const description = forget ? `${failed} · next terminal will use the host's default` : failed;
    toast.error(`${which} could not start on this host`, { description });
}
