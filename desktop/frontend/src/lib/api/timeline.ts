import { authJSON } from "../auth";
import type { ActivityItem } from "./activities";
import type { Alert } from "./alerts";
import type { AuthEvent } from "./auth_events";
import type { HostCommandHistoryEntry, SessionRow } from "./hosts";
import type { ChangeKind, InventoryChange } from "./inventory_changes";
import type { ValueRedaction } from "./inventory_views";
import { type Page, pagePath } from "./paging";

// What happened on a host and to it, by time, from several sources (#468).

export type TimelineSourceName =
    | "changes"
    | "logins"
    | "failed_logins"
    | "commands"
    | "connections"
    | "alerts"
    | "platypus";

/** One event. Of change to activity it has the one of its source. */
export interface TimelineEvent {
    at_us: number;
    source: TimelineSourceName;
    // seen: a collection first saw it then. It happened before that, and
    // after after_us if that is known.
    time: "occurred" | "seen";
    after_us?: number;
    // Whose time it is. That of a host can be wrong.
    clock: "host" | "server";
    change?: InventoryChange;
    login?: AuthEvent;
    command?: HostCommandHistoryEntry;
    connection?: { online: boolean; session: SessionRow };
    alert?: Alert;
    activity?: ActivityItem;
}

export interface TimelineSource {
    source: TimelineSourceName;
    // The caller may read it; and it was asked for, too.
    allowed: boolean;
    shown: boolean;
    needs: string;
    // Permissions for alerts the caller does not see.
    also_needs?: string[];
    // How far back it goes; absent when it has nothing.
    since_us?: number;
    // Of changes: the inventory kinds nothing was collected of.
    not_collected?: ChangeKind[];
    // Those of which the host has more than is compared.
    limited?: ChangeKind[];
}

export interface TimelinePage extends Page<TimelineEvent>, ValueRedaction {
    sources: TimelineSource[];
    since_unix?: number;
    // Events a host dates more than 5 minutes into the future; not listed.
    ahead?: number;
    // Commands without a time first seen until then are not listed.
    undated_until_unix?: number;
    names_hidden?: boolean;
}

export interface TimelineFilter {
    source?: readonly string[];
    severity?: readonly string[];
    // Of changes, and leaves only them.
    kind?: readonly string[];
    change?: readonly string[];
    user?: string;
    q?: string;
    // Unix seconds; until is not included.
    since?: number;
    until?: number;
}

export async function listHostTimeline(
    pid: string,
    hid: string,
    { source = [], severity = [], kind = [], change = [], ...filter }: TimelineFilter,
    cursor?: string,
): Promise<TimelinePage> {
    const params = new URLSearchParams();
    for (const [name, values] of Object.entries({ source, severity, kind, change })) for (const v of values) params.append(name, v);
    for (const [name, v] of Object.entries(filter)) if (v) params.set(name, String(v));
    const { events, ...page } = await authJSON<Omit<TimelinePage, "items"> & { events: TimelineEvent[] }>(
        pagePath(`/api/v1/projects/${pid}/hosts/${hid}/timeline?${params}`, { cursor }),
    );
    return { items: events, ...page };
}
