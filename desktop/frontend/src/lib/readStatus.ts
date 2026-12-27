import type * as api from "./api/schema.gen";

/** How the last reading of a host went, and whether it is being read. */
export const readStatus = (status: api.InventoryStatusResult | undefined, read: string) =>
    status?.kinds.find((k) => k.kind === read) ?? status?.reads.find((r) => r.read === read);
