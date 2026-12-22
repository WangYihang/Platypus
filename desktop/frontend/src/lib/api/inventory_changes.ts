import { authJSON } from "../auth";
import type { Severity } from "./hosts";
import type { ValueRedaction } from "./inventory_views";
import { type Page, pagePath } from "./paging";

// What appeared, went or changed on a host between two collections (#453).

export type ChangeKind =
    | "autostart"
    | "containers"
    | "credential_files"
    | "developer_tools"
    | "environment"
    | "git_repositories"
    | "hardware"
    | "network_security"
    | "package_audit"
    | "ssh_audit";
export type ChangeType = "added" | "removed" | "changed" | "many";

/** One field, before and after. Of an added item only after is set. */
export interface ChangeDetail {
    field: string;
    before?: string;
    after?: string;
    // The text was longer.
    cut?: boolean;
    // It changed, and the value is not kept: that of a variable.
    omitted?: boolean;
}

export interface InventoryChange {
    id: string;
    host_id: string;
    hostname: string;
    // It happened between after_at_unix and seen_at_unix. Without the first
    // the item may be older: it could not be read before.
    seen_at_unix: number;
    after_at_unix?: number;
    // By the host's clock.
    host_time_unix?: number;
    kind: ChangeKind;
    item: string;
    change: ChangeType;
    // Untrusted: read from the host.
    title: string;
    // Whose it is, not who changed it.
    user?: string;
    place?: string;
    severity: Severity;
    fields: ChangeDetail[];
}

export interface HostChangesPage extends Page<InventoryChange>, ValueRedaction {
    // When recording began, by kind.
    since_unix: Partial<Record<ChangeKind, number>>;
    // Kinds of which the host has more than is compared.
    limited?: ChangeKind[];
}

export interface ChangeFilter {
    kind?: readonly string[];
    change?: readonly string[];
    severity?: readonly string[];
    user?: string;
    q?: string;
    // Unix seconds; until is not included.
    since?: number;
    until?: number;
}

export async function listHostChanges(
    pid: string,
    hid: string,
    { kind = [], change = [], severity = [], ...filter }: ChangeFilter,
    cursor?: string,
): Promise<HostChangesPage> {
    const params = new URLSearchParams();
    for (const [name, values] of Object.entries({ kind, change, severity })) for (const v of values) params.append(name, v);
    for (const [name, v] of Object.entries(filter)) if (v) params.set(name, String(v));
    const { changes, ...page } = await authJSON<Omit<HostChangesPage, "items"> & { changes: InventoryChange[] }>(
        pagePath(`/api/v1/projects/${pid}/hosts/${hid}/changes?${params}`, { cursor }),
    );
    return { items: changes, ...page };
}
