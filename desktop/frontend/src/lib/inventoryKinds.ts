// Kept out of lib/api, so tests that mock the API still have it.

// INVENTORY_KINDS are the kinds of data collected from a host, in display
// order.
export const INVENTORY_KINDS = [
    { kind: "environment", label: "Environment" },
    { kind: "command_history", label: "Command history" },
    { kind: "ssh_audit", label: "SSH configuration and keys" },
    { kind: "auth_events", label: "Logins" },
    { kind: "autostart", label: "Autostart" },
    { kind: "containers", label: "Containers" },
    { kind: "credential_files", label: "Credential files" },
    { kind: "network_security", label: "Network security" },
    { kind: "package_audit", label: "Updates & trust" },
    { kind: "hardware", label: "Hardware" },
    { kind: "developer_tools", label: "Developer tools" },
    { kind: "git_repositories", label: "Git repositories" },
    { kind: "file_integrity", label: "File integrity" },
    { kind: "neighbours", label: "Neighbours" },
    { kind: "services", label: "Services" },
    { kind: "backups", label: "Backups" },
] as const;

// POLICY_KINDS are what the inventory policy has a switch for: the kinds,
// and the usage agents send.
export const POLICY_KINDS = [...INVENTORY_KINDS, { kind: "metrics", label: "Usage (CPU, memory, disks, network)" }] as const;

// OPT_IN_KIND is collected, on demand too, only where the policy switches it
// on: it lists machines of others.
export const OPT_IN_KIND = "neighbours";

export type PolicyKind = (typeof POLICY_KINDS)[number]["kind"];

export type InventoryKind = (typeof INVENTORY_KINDS)[number]["kind"];

export const inventoryLabel = (kind: InventoryKind): string =>
    INVENTORY_KINDS.find((k) => k.kind === kind)?.label ?? kind;

// What the server puts in place of a value it hides.
export const INVENTORY_MASK = "[redacted]";
