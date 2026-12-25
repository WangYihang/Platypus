import { Suspense, createElement } from "react";
import { toast } from "sonner";

import { lazyPart } from "@/components/lazyPart";
import { hostName } from "@/lib/hostName";
import { ACCESS_ENDED, AGENT_RECONNECTED, LINK_LOST, endedBy, projectDeleted, shellFailure } from "@/lib/terminalClose";
import { DEFAULT_SHELL, rememberShell, rememberedShell, shellName } from "@/lib/terminalShells";
import type { ShownAct } from "@/share/acts";
import { t, withTexts } from "@/i18n";

// Seldom needed.
const EndedWhy = lazyPart(withTexts(() => import("./EndedWhy"), "share"));

// Long enough to read: the terminal it explains is gone already.
const READ_MS = 20_000;

type Ended = { host: { id: string } & Parameters<typeof hostName>[0]; shell: string; container?: { name: string }; acts?: ShownAct[] };

// reportTerminalEnd says in a toast why a terminal closed by itself: its
// tab, and with it the terminal's last line, is gone. Toasts about one
// host's link replace each other, as one break ends all its terminals.
export function reportTerminalEnd(reason: string | undefined, entry: Ended): void {
    const name = endedBy(reason);
    if (name !== undefined) {
        toast.error(t("terminal:ended.byOther", { name, host: hostName(entry.host) }), { duration: READ_MS });
        return;
    }
    reportShellFailure(reason, entry);
    const options = { id: `terminal-link:${entry.host.id}`, duration: READ_MS };
    const host = hostName(entry.host);
    if (reason?.includes(AGENT_RECONNECTED)) {
        toast.error(t("terminal:ended.reconnected", { host }), {
            ...options,
            description: whyOf(t("terminal:ended.reconnectedWhy"), entry),
        });
    } else if (reason?.includes(LINK_LOST)) {
        toast.error(t("terminal:ended.lost", { host }), {
            ...options,
            description: whyOf(t("terminal:ended.lostWhy"), entry),
        });
    } else if (projectDeleted(reason)) {
        toast.error(t("terminal:ended.deleted", { host }), {
            ...options,
            description: t("terminal:ended.deletedWhy"),
        });
    } else if (reason?.includes(ACCESS_ENDED)) {
        toast.error(t("terminal:ended.access", { host }), {
            ...options,
            description: t("terminal:ended.accessWhy"),
        });
    }
}

// whyOf is why the link of entry broke, with who did it if somebody did.
const whyOf = (why: string, { acts }: Ended) => (acts?.length ? createElement(Suspense, { fallback: why }, createElement(EndedWhy, { why, acts })) : why);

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
    if (entry.container) {
        toast.error(t("terminal:ended.container", { name: entry.container.name }), { description: failed, duration: READ_MS });
        return;
    }
    const forget = entry.shell !== DEFAULT_SHELL && rememberedShell(entry.host.id) === entry.shell;
    if (forget) rememberShell(entry.host.id, DEFAULT_SHELL);
    const which = entry.shell ? shellName(entry.shell) : t("terminal:ended.defaultShell");
    const description = forget ? t("terminal:ended.shellForgotten", { error: failed }) : failed;
    toast.error(t("terminal:ended.shell", { shell: which }), { description });
}
