import dayjs from "dayjs";

import type { ChangeKind, ChangeType, InventoryChange } from "@/lib/api";
import { clockTime } from "@/lib/time";

import type { HostViewKey } from "../views";

export const CHANGE_LABEL: Record<ChangeType, string> = { added: "Added", removed: "Removed", changed: "Changed", many: "More" };

export const KIND_LABEL: Record<ChangeKind, string> = { autostart: "Autostart", containers: "Containers", environment: "Environment", ssh_audit: "SSH" };

const FIELD_LABEL: Record<string, string> = { image_id: "Image ID" };

export const fieldLabel = (field: string) =>
    FIELD_LABEL[field] ?? field.charAt(0).toUpperCase() + field.slice(1).replaceAll("_", " ");

const VIEW: Record<ChangeKind, HostViewKey> = { autostart: "autostart", containers: "containers", environment: "environment", ssh_audit: "ssh" };

/** The view that has the item, with a search for it where there is one. */
export function viewOf({ kind, place }: Pick<InventoryChange, "kind" | "place">): string {
    const search = kind !== "ssh_audit" && place ? `?q=${encodeURIComponent(place)}` : "";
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
    const known = kinds.flatMap((k) => (since[k] ? [`${KIND_LABEL[k]} since ${dayjs(since[k] * 1000).format("D MMM YYYY")}`] : []));
    const missing = kinds.filter((k) => !since[k]).map((k) => KIND_LABEL[k]);
    return [
        known.length > 0 && `Recorded: ${known.join(", ")}.`,
        missing.length > 0 && `Not collected yet: ${missing.join(", ")}.`,
    ]
        .filter(Boolean)
        .join(" ");
}
