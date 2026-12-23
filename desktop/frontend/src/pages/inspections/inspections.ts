import { t, word } from "@/i18n";
import type { Tone } from "@/layout/theme";
import {
    type InspectionChange,
    type InspectionCheck,
    type InspectionCheckID,
    type InspectionCounts,
    type InspectionResultName,
    type InspectionRun,
    type InspectionSchedule,
} from "@/lib/api";

interface Check {
    /** The view of the host that has the details. */
    view: string;
    /** The parameters it has beside the age, as they start. */
    params: Omit<InspectionCheck, "check">;
}

const severity = { severity: "medium" } as const;

// The checks, in the order the server returns them.
export const CHECKS: Readonly<Record<InspectionCheckID, Check>> = {
    ssh_logins: { view: "ssh", params: severity },
    ssh_keys: { view: "ssh", params: severity },
    ssh_server: { view: "ssh", params: severity },
    sudo: { view: "autostart", params: severity },
    persistence: { view: "autostart", params: severity },
    containers: { view: "containers", params: severity },
    credential_files: { view: "credential-files", params: severity },
    exposed_services: { view: "network-security", params: severity },
    certificates: { view: "network-security", params: severity },
    allowed_ports: { view: "network-security", params: { ports: [] } },
    disk: { view: "usage", params: { percent: 90 } },
    hardware: { view: "hardware", params: severity },
    updates: { view: "package-audit", params: severity },
    package_sources: { view: "package-audit", params: severity },
    changed_files: { view: "package-audit", params: { ...severity, max_age_hours: 720 } },
};

export const CHECK_IDS = Object.keys(CHECKS) as InspectionCheckID[];

/** A server may have checks this page does not know. */
export const checkLabel = (id: string): string => word("inspections:check", id);
export const checkView = (id: string) => (CHECKS as Record<string, Check | undefined>)[id]?.view;

const MAX_AGE_HOURS = 48;

export const newCheck = (check: InspectionCheckID): InspectionCheck => ({ check, max_age_hours: MAX_AGE_HOURS, ...CHECKS[check].params });

// One needs an answer, for the other somebody must check the files of each host first.
const NOT_AT_FIRST: readonly InspectionCheckID[] = ["allowed_ports", "changed_files"];

/** Where a new inspection starts. */
export const baseline = (): InspectionCheck[] => CHECK_IDS.filter((id) => !NOT_AT_FIRST.includes(id)).map(newCheck);

// The worst first, as the counts are shown.
export const RESULTS: Readonly<Record<InspectionResultName, Tone>> = {
    failed: "danger",
    warning: "warning",
    unknown: "neutral",
    passed: "success",
    not_applicable: "neutral",
};

export const CHANGES: Readonly<Record<InspectionChange, Tone>> = {
    newly_failed: "danger",
    still_failing: "neutral",
    fixed: "success",
    no_longer_known: "warning",
    first: "neutral",
};

/** What a filter on results, or on changes, offers. */
export const resultOptions = () => Object.keys(RESULTS).map((value) => ({ value, label: word("inspections:result", value) }));
export const changeOptions = () => Object.keys(CHANGES).map((value) => ({ value, label: word("inspections:change", value) }));

/** The filter that leaves out what needs no look. */
export const NOT_PASSED: readonly [string, string][] = ["failed", "warning", "unknown"].map((r) => ["result", r]);

/** The results of all checks the caller may see, together. */
export function totals(run: InspectionRun): InspectionCounts {
    const sum: InspectionCounts = { passed: 0, failed: 0, warning: 0, unknown: 0, not_applicable: 0, newly_failed: 0, fixed: 0 };
    for (const { counts } of run.checks) {
        for (const k of Object.keys(sum) as (keyof InspectionCounts)[]) sum[k] += counts?.[k] ?? 0;
    }
    return sum;
}

export const weekdayLabel = (day: string) => word("inspections:weekday", day);

export function scheduleText(s?: InspectionSchedule): string {
    if (!s) return t("inspections:schedule.byHand");
    const when = { at: s.at, zone: s.time_zone };
    if (s.every === "day") return t("inspections:schedule.daily", when);
    return t("inspections:schedule.weekly", { ...when, weekday: weekdayLabel(s.weekday ?? "week") });
}

export const startedBy = (run: InspectionRun): string =>
    run.started_by ? run.started_by_name || t("common:deletedUser") : t("inspections:schedule.itself");
