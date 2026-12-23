// Kept out of lib/api, so tests that mock the API still have it.

import { word } from "@/i18n";

// The label in the language of the moment it is read.
function named<K extends string>(kind: K) {
    return {
        kind,
        get label() {
            return word("inventory:kind", kind);
        },
    };
}

// INVENTORY_KINDS are the kinds of data collected from a host, in display
// order.
export const INVENTORY_KINDS = [
    named("environment"),
    named("command_history"),
    named("ssh_audit"),
    named("auth_events"),
    named("autostart"),
    named("containers"),
    named("credential_files"),
    named("network_security"),
    named("package_audit"),
    named("hardware"),
    named("developer_tools"),
    named("git_repositories"),
    named("file_integrity"),
    named("neighbours"),
    named("services"),
    named("backups"),
    named("vulnerabilities"),
] as const;

// POLICY_KINDS are what the inventory policy has a switch for: the kinds,
// and the usage agents send.
export const POLICY_KINDS = [...INVENTORY_KINDS, named("metrics")] as const;

// OPT_IN_KIND is collected, on demand too, only where the policy switches it
// on: it lists machines of others.
export const OPT_IN_KIND = "neighbours";

export type PolicyKind = (typeof POLICY_KINDS)[number]["kind"];

export type InventoryKind = (typeof INVENTORY_KINDS)[number]["kind"];

export const inventoryLabel = (kind: InventoryKind): string => word("inventory:kind", kind);

// What the server puts in place of a value it hides.
export const INVENTORY_MASK = "[redacted]";
