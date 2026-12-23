import { auditAPI } from "./audits";
import type * as api from "./schema.gen";

/** A service or timer of a host (#583). What is not known is left out. */
export type HostService = api.Service;

export const hostServices = auditAPI<HostService>("services", "items");
