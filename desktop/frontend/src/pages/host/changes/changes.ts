import dayjs from "dayjs";

import type { ChangeKind, ChangeType, InventoryChange } from "@/lib/api";
import { clockTime } from "@/lib/time";

import type { HostViewKey } from "../views";

export const CHANGE_LABEL: Record<ChangeType, string> = { added: "Added", removed: "Removed", changed: "Changed", many: "More" };

export const KIND_LABEL: Record<ChangeKind, string> = {
    autostart: "Autostart",
    containers: "Containers",
    credential_files: "Credential files",
    developer_tools: "Developer tools",
    environment: "Environment",
    git_repositories: "Repositories",
    hardware: "Hardware",
    network_security: "Network security",
    package_audit: "Updates & trust",
    ssh_audit: "SSH",
};

const FIELD_LABEL: Record<string, string> = { image_id: "Image ID", urls: "URLs" };

export const fieldLabel = (field: string) =>
    FIELD_LABEL[field] ?? field.charAt(0).toUpperCase() + field.slice(1).replaceAll("_", " ");

const VIEW: Record<ChangeKind, HostViewKey> = {
    autostart: "autostart",
    containers: "containers",
    credential_files: "credential-files",
    developer_tools: "developer-tools",
    environment: "environment",
    git_repositories: "repositories",
    hardware: "hardware",
    network_security: "network-security",
    package_audit: "package-audit",
    ssh_audit: "ssh",
};

// Views of several tables, which have no search in common.
const NO_SEARCH: readonly ChangeKind[] = ["hardware", "network_security", "package_audit", "ssh_audit"];

/** The view that has the item, with a search for it where there is one. */
export function viewOf({ kind, place }: Pick<InventoryChange, "kind" | "place">): string {
    const search = place && !NO_SEARCH.includes(kind) ? `?q=${encodeURIComponent(place)}` : "";
    return VIEW[kind] + search;
}

/** When it happened, as far as that is known. */
export function happened({ after_at_unix: after, seen_at_unix: seen }: Pick<InventoryChange, "after_at_unix" | "seen_at_unix">, now = new Date()) {
    const to = clockTime(seen * 1000, now);
    if (!after) return `Seen ${to}, may be older`;
    const [from, until] = [dayjs(after * 1000), dayjs(seen * 1000)];
    if (!from.isSame(until, "day")) return `Between ${clockTime(after * 1000, now)} and ${to}`;
    const day = until.isSame(now, "day") ? "today" : `on ${until.format(until.isSame(now, "year") ? "D MMM" : "D MMM YYYY")}`;
    return `Between ${from.format("HH:mm")} and ${until.format("HH:mm")} ${day}`;
}

/** Since when changes are recorded, and of what nothing was collected. */
export function recordedSince(since: Partial<Record<ChangeKind, number>>): string {
    const kinds = Object.keys(KIND_LABEL) as ChangeKind[];
    const days = new Map<string, ChangeKind[]>();
    for (const k of kinds.filter((k) => since[k]).sort((a, b) => since[a]! - since[b]!)) {
        const day = dayjs(since[k]! * 1000).format("D MMM YYYY");
        days.set(day, [...(days.get(day) ?? []), k]);
    }
    const names = (of: ChangeKind[]) => of.map((k) => KIND_LABEL[k]).join(", ");
    const missing = kinds.filter((k) => !since[k]);
    return [
        ...[...days].map(([day, of]) => `Recorded since ${day}: ${names(of)}.`),
        ...(missing.length > 0 ? [`Not collected: ${names(missing)}.`] : []),
    ].join(" ");
}
