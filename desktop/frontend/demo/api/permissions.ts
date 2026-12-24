import type * as api from "@/lib/api/schema.gen";

// Both are from the migrations of the server.
import catalog from "./catalog/permissions.json";
import { USER } from "./about";

export const PERMISSIONS: api.PermissionDTO[] = catalog.permissions;
export const ROLES = catalog.roles;
/** What the visitor may do. */
export const HELD: string[] = ROLES.find((r) => r.slug === USER.role)!.permissions;

/** A role or a token as somebody writes it. */
export type Document = Record<string, unknown> & { permissions?: string[]; projects?: "all" | string[]; addresses?: string[] };

/** The permissions that files:* and the like stand for, and what none is called. */
export function permissionsOf(patterns: string[] = []): { known: string[]; unknown: string[] } {
    const of = (p: string) => PERMISSIONS.filter(({ slug }) => slug === p || (p.endsWith("*") && slug.startsWith(p.slice(0, -1)))).map(({ slug }) => slug);
    return { known: [...new Set(patterns.flatMap(of))].sort(), unknown: patterns.filter((p) => of(p).length === 0) };
}
