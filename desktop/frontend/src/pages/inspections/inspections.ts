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
    label: string;
    /** What fails it. */
    about: string;
    /** The view of the host that has the details. */
    view: string;
    /** The parameters it has beside the age, as they start. */
    params: Omit<InspectionCheck, "check">;
}

const severity = { severity: "medium" } as const;

// The checks, in the order the server returns them.
export const CHECKS: Readonly<Record<InspectionCheckID, Check>> = {
    ssh_logins: { label: "SSH logins", about: "Login as root, with a password or with an empty one", view: "ssh", params: severity },
    ssh_keys: { label: "SSH keys", about: "Weak, unrestricted, shared or badly protected keys", view: "ssh", params: severity },
    ssh_server: { label: "SSH server", about: "Other findings of the SSH audit, such as weak ciphers", view: "ssh", params: severity },
    sudo: { label: "Sudo", about: "Rules without a password or for everyone", view: "autostart", params: severity },
    persistence: { label: "Autostart", about: "Findings on services, timers and cron jobs", view: "autostart", params: severity },
    containers: { label: "Containers", about: "Findings on containers, such as privileged ones", view: "containers", params: severity },
    credential_files: { label: "Credential files", about: "Files with credentials that others can read or write", view: "credential-files", params: severity },
    exposed_services: { label: "Exposed services", about: "Databases and cleartext services others can reach, no firewall", view: "network-security", params: severity },
    certificates: { label: "Certificates", about: "Expired, soon to expire or weak", view: "network-security", params: severity },
    allowed_ports: { label: "Allowed ports", about: "A port that others can reach and that is not on your list", view: "network-security", params: { ports: [] } },
    disk: { label: "Disk space", about: "A file system that is too full", view: "usage", params: { percent: 90 } },
    hardware: { label: "Hardware", about: "Findings on hardware and kernel, such as a degraded RAID", view: "hardware", params: severity },
    updates: { label: "Updates", about: "Security updates or a restart pending, or no recent look for updates", view: "package-audit", params: severity },
    package_sources: { label: "Package sources", about: "Repositories that are not signed, or that others can change", view: "package-audit", params: severity },
    changed_files: { label: "Changed programs", about: "Programs that differ from their package, once someone has checked the files", view: "package-audit", params: { ...severity, max_age_hours: 720 } },
};

export const CHECK_IDS = Object.keys(CHECKS) as InspectionCheckID[];

/** A server may have checks this page does not know. */
export const checkLabel = (id: string): string => (CHECKS as Record<string, Check | undefined>)[id]?.label ?? id;
export const checkView = (id: string) => (CHECKS as Record<string, Check | undefined>)[id]?.view;

const MAX_AGE_HOURS = 48;

export const newCheck = (check: InspectionCheckID): InspectionCheck => ({ check, max_age_hours: MAX_AGE_HOURS, ...CHECKS[check].params });

// One needs an answer, for the other somebody must check the files of each host first.
const NOT_AT_FIRST: readonly InspectionCheckID[] = ["allowed_ports", "changed_files"];

/** Where a new inspection starts. */
export const baseline = (): InspectionCheck[] => CHECK_IDS.filter((id) => !NOT_AT_FIRST.includes(id)).map(newCheck);

// The worst first, as the counts are shown.
export const RESULTS: Readonly<Record<InspectionResultName, { label: string; tone: Tone }>> = {
    failed: { label: "Failed", tone: "danger" },
    warning: { label: "Warning", tone: "warning" },
    unknown: { label: "Unknown", tone: "neutral" },
    passed: { label: "Passed", tone: "success" },
    not_applicable: { label: "Not applicable", tone: "neutral" },
};

export const CHANGES: Readonly<Record<InspectionChange, { label: string; tone: Tone }>> = {
    newly_failed: { label: "Newly failed", tone: "danger" },
    still_failing: { label: "Still failing", tone: "neutral" },
    fixed: { label: "Fixed", tone: "success" },
    no_longer_known: { label: "No longer known", tone: "warning" },
    first: { label: "Not checked before", tone: "neutral" },
};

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

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export const weekdayLabel = capital;

export function scheduleText(s?: InspectionSchedule): string {
    if (!s) return "By hand only";
    return `Every ${s.every === "week" ? capital(s.weekday ?? "week") : "day"} at ${s.at} (${s.time_zone})`;
}

export const startedBy = (run: InspectionRun): string =>
    run.started_by ? run.started_by_name || "a deleted user" : "its schedule";
