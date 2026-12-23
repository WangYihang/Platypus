import type * as api from "./schema.gen";

// What appeared, went or changed on a host between two collections (#453).

export type ChangeKind = api.InventoryChangeView["kind"];
export type ChangeType = api.InventoryChangeView["change"];

/** One field, before and after. Of an added item only after is set. */
export type ChangeDetail = api.ChangeDetail;

export type InventoryChange = api.InventoryChangeView;
