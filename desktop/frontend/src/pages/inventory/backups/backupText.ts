import type { QueryClient } from "@tanstack/react-query";

import { type T, word } from "@/i18n";
import type { Tone } from "@/layout/theme";
import type { BackupCheckFields, BackupOnHost, BackupResult, BackupState } from "@/lib/api";
import { findingText } from "@/lib/findingText";
import { qk } from "@/lib/queryKeys";

/** The states, what needs attention first. */
export const STATES: Record<BackupState, Tone> = {
    problem: "danger",
    unchecked: "warning",
    stale: "warning",
    none: "neutral",
    good: "success",
    absent: "neutral",
};
export const ORDER = Object.keys(STATES) as BackupState[];

const DAY = 24;

/** "26 hours", "7 days" */
export function howLong(t: T, seconds: number): string {
    const hours = Math.round(seconds / 3600);
    return hours % DAY === 0 && hours >= 2 * DAY ? t("backups:days", { count: hours / DAY }) : t("backups:hours", { count: hours });
}

export const target = (c: BackupCheckFields) => c.path || c.unit || "";

/** The texts of what is wrong, in the user's language. */
export const resultText = (r: Partial<BackupResult> = {}) => findingText(`backups.${r.problem}`, r);

/** What the state means here; nothing for a good one. */
export function whatIsWrong(t: T, { state, result }: BackupOnHost): string {
    switch (state) {
        case "good":
            return "";
        case "problem":
            return resultText(result).title ?? "";
        case "unchecked":
            return word("backups:why", result?.why ?? "");
        case "absent":
        case "stale":
            return t(`backups:meaning.${state}`);
        default:
            return t("backups:meaning.none");
    }
}

/** After a check was changed or a host looked at. The hosts of a deleted check are gone with it. */
export function reloadBackups(queryClient: QueryClient, projectID: string, deleted = false) {
    void queryClient.invalidateQueries({ queryKey: qk.backupChecks(projectID), exact: deleted });
    for (const queryKey of [qk.hostBackups(projectID), qk.problems(projectID)]) void queryClient.invalidateQueries({ queryKey });
}
