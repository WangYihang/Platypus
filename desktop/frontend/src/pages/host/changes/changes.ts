import type { ChangeKind, ChangeType, InventoryChange } from "@/lib/api";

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
