import type { BulkTask, BulkTaskHost, BulkTaskKind, PackageFix, PackageUpdates } from "@/lib/api";
import { listWords } from "@/lib/listWords";
import { packageVersion } from "@/lib/packageVersion";
import { t, word } from "@/i18n";

// What a check for package updates and an install say of a task and its hosts
// (#616).

export const isPackageKind = (kind: BulkTaskKind) => kind === "package_check" || kind === "package_install";

/** The title that the server gives a check or an install of these only. */
const SECURITY_TITLE = "security updates";
const ALL_TITLE = "all updates";

/** Whether it is for a known vulnerability, which then is its title (#700). */
export const isFix = ({ kind, title }: BulkTask) => isPackageKind(kind) && title !== SECURITY_TITLE && title !== ALL_TITLE;

/** What a host has as its code: those it was done on, and those that cannot be updated. */
export const FIX_CODES = {
    done: ["updatable", "repaired", "needs_restart", "needs_service_restart", "still_there", "not_known"],
    cannot: ["held", "blocked", "needs_pro", "no_repair", "no_kernel_package", "unsupported", "not_root"],
} as const;

export type FixOutcome = (typeof FIX_CODES.done)[number] | "cannot_update";

export function fixOutcome({ packages, state, code }: BulkTaskHost): FixOutcome | undefined {
    if (!packages?.fix) return undefined;
    if (state === "failed") return FIX_CODES.cannot.some((c) => c === code) ? "cannot_update" : undefined;
    return FIX_CODES.done.find((c) => c === code);
}

export function packageTaskTitle(task: BulkTask): string {
    const { kind, title } = task;
    if (isFix(task)) return t(kind === "package_check" ? "tasks:title.checkFix" : "tasks:title.installFix", { id: title });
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
    if (p?.fix && fixOutcome(h)) return fixSentence(h, p, p.fix);
    const failure = h.code ? word("tasks:updates.code", h.code, "") : "";
    if (h.state !== "succeeded") return failure || (h.error ?? "");
    return p ? summary(kind === "package_check", p) : "";
}

/** What an update for a vulnerability would do on a host, did there, or why it cannot. */
function fixSentence({ code }: BulkTaskHost, p: PackageUpdates, fix: PackageFix): string {
    const pkg = fix.package;
    const to = packageVersion(fix.to);
    const now = t("tasks:fix.now", { package: pkg, to });
    switch (code) {
        case "updatable":
            return fixPlan(p, fix);
        case "repaired":
            return now;
        case "needs_restart":
            return `${now} · ${t("tasks:updates.restart.needed")}`;
        case "needs_service_restart":
            return `${now} · ${t("tasks:fix.uses", { names: listWords(fix.services ?? []) })}`;
        default:
            return fixCannot(code ?? "", to, fix);
    }
}

function fixCannot(code: string, to: string, fix: PackageFix): string {
    switch (code) {
        case "held":
        case "blocked":
            return t(`tasks:fix.${code}`, { names: listWords(fix.in_the_way ?? []) });
        case "no_repair":
        case "still_there":
            return fix.fixed ? t(`tasks:fix.${code}`, { to, fixed: packageVersion(fix.fixed) }) : t("tasks:fix.none");
        case "needs_pro":
        case "no_kernel_package":
        case "not_known":
            return t(`tasks:fix.${code}`);
        default:
            return word("tasks:updates.code", code, "");
    }
}

function fixPlan(p: PackageUpdates, { package: pkg, from, to }: PackageFix): string {
    return [
        from && to ? t("tasks:fix.update", { package: pkg, from: packageVersion(from), to: packageVersion(to) }) : pkg,
        t("tasks:fix.packages", { count: p.updated + p.added }),
        p.removed > 0 && t("tasks:updates.willRemove", { count: p.removed }),
    ].filter(Boolean).join(" · ");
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
