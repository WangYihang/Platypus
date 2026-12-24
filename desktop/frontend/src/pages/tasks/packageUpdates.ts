import type { BulkTask, BulkTaskHost, BulkTaskKind, PackageUpdates } from "@/lib/api";
import { t, word } from "@/i18n";

// What a check for package updates and an install say of a task and its hosts
// (#616).

export const isPackageKind = (kind: BulkTaskKind) => kind === "package_check" || kind === "package_install";

/** The title that the server gives a check or an install of these only. */
const SECURITY_TITLE = "security updates";

export function packageTaskTitle({ kind, title }: BulkTask): string {
    const security = title === SECURITY_TITLE;
    if (kind === "package_check") return t(security ? "tasks:title.checkSecurity" : "tasks:title.checkAll");
    return t(security ? "tasks:title.installSecurity" : "tasks:title.installAll");
}

const DAY_MS = 24 * 60 * 60 * 1000;

/** Whether the server refuses to install what a check found. */
export const checkIsOld = (check: BulkTask, now = Date.now()) => now - (check.finished_at_ms ?? 0) > DAY_MS;

export const hasUpdates = (h: BulkTaskHost) =>
    h.state === "succeeded" && !!h.packages && h.packages.updated + h.packages.added + h.packages.removed > 0;

/** What became of a host in a sentence, or how far it is. */
export function packageSentence(kind: BulkTaskKind, h: BulkTaskHost): string {
    const p = h.packages;
    if (h.state === "running") return p?.phase ? t(`tasks:updates.phase.${p.phase}`) : "";
    const failure = h.code ? word("tasks:updates.code", h.code, "") : "";
    if (h.state !== "succeeded") return failure || (h.error ?? "");
    return p ? summary(kind === "package_check", p) : "";
}

function summary(check: boolean, p: PackageUpdates): string {
    const parts = [
        p.updated > 0 && t(check ? "tasks:updates.found" : "tasks:updates.done", { count: p.updated }),
        p.added > 0 && t("tasks:updates.added", { count: p.added }),
        p.removed > 0 && t(check ? "tasks:updates.willRemove" : "tasks:updates.removed", { count: p.removed }),
    ].filter((v) => v !== false);
    if (parts.length === 0) parts.push(t(check ? "tasks:updates.none" : "tasks:updates.nothing"));
    if (p.restart && p.restart !== "not_needed") parts.push(t(`tasks:updates.restart.${p.restart}`));
    if (p.held?.length) parts.push(t("tasks:updates.held", { names: p.held.join(", ") }));
    if (p.kept_files?.length) parts.push(t("tasks:updates.kept", { count: p.kept_files.length }));
    if (p.lists_failed) parts.push(t("tasks:updates.listsFailed"));
    return parts.join(" · ");
}
