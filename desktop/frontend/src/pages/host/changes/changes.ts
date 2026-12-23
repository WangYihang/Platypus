import type { ChangeKind, ChangeType, InventoryChange } from "@/lib/api";

import type { HostViewKey } from "../views";
import { t, word } from "@/i18n";

export const CHANGE_TYPES: readonly ChangeType[] = ["added", "removed", "changed", "many"];

export const changeLabel = (type: ChangeType) => word("host:changes.type", type);

export const fieldLabel = (field: string) =>
    word("host:changes.field", field, field.charAt(0).toUpperCase() + field.slice(1).replaceAll("_", " "));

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

export const CHANGE_KINDS = Object.keys(VIEW) as ChangeKind[];

/** A kind is called as the view that has it. */
export const kindLabel = (kind: ChangeKind) => (VIEW[kind] ? t(`layout:views.${VIEW[kind]}`) : kind);

// Views of several tables, which have no search in common.
const NO_SEARCH: readonly ChangeKind[] = ["hardware", "network_security", "package_audit", "ssh_audit"];

/** The view that has the item, with a search for it where there is one. */
export function viewOf({ kind, place }: Pick<InventoryChange, "kind" | "place">): string {
    const search = place && !NO_SEARCH.includes(kind) ? `?q=${encodeURIComponent(place)}` : "";
    return VIEW[kind] + search;
}
