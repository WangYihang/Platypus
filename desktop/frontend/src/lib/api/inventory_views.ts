import type * as api from "./schema.gen";

// What the views of the inventory kinds with findings have in common.

export type InventoryFinding = api.InventoryFinding;

/** What the stored collection of a kind covers. */
export type InventoryHead = Pick<api.HostAudit, "collected" | "collected_at_unix" | "incomplete" | "incomplete_reasons">;

export type ValueRedaction = Pick<api.HostListeners, "redaction" | "masked_values">;

/** Something that could not be read or understood. */
export type InventoryWarning = api.HostauditWarning;
