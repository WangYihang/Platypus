import type * as api from "@/lib/api/schema.gen";

// Both are from the migrations of the server.
import catalog from "./catalog/permissions.json";
import { USER } from "./about";

export const PERMISSIONS: api.PermissionDTO[] = catalog.permissions;
export const ROLES = catalog.roles;
/** What the visitor may do. */
export const HELD: string[] = ROLES.find((r) => r.slug === USER.role)!.permissions;
