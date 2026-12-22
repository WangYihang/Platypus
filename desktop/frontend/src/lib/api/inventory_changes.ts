import type { Severity } from "./hosts";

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
