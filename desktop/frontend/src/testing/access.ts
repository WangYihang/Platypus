import { type Access, type Permission, type PermissionAccess, toAccess } from "@/lib/permissions";

// The permissions of the builtin project roles, as the migrations seed
// them, that the UI asks for; an admin here is also a global one.
const VIEWER: Permission[] = ["activity:read", "inventory:read", "recordings:read"];
const OPERATOR: Permission[] = [
    ...VIEWER,
    "alerts:ack",
    "files:delete",
    "files:read",
    "files:write",
    "hosts:exec",
    "hosts:scan",
    "inventory:accept",
    "inventory:refresh",
    "rpc:invoke",
    "tunnels:open",
];
const ADMIN: Permission[] = [
    ...OPERATOR,
    "admin:roles",
    "admin:settings",
    "admin:users",
    "alerts:manage",
    "desktops:open",
    "hosts:annotate",
    "hosts:enroll",
    "hosts:logs",
    "hosts:manage",
    "hosts:upgrade",
    "inventory:policy",
    "plugins:manage",
    "plugins:read",
    "projects:create",
    "projects:delete",
    "projects:settings",
    "recordings:read-input",
];
const HELD: Record<string, readonly Permission[]> = { viewer: VIEWER, operator: OPERATOR, admin: ADMIN };

// permissionsOf is what the server answers for a builtin role, or for a
// custom one with these permissions.
export const permissionsOf = (role: string | readonly Permission[]): PermissionAccess[] => {
    const held = typeof role === "string" ? HELD[role]! : role;
    return ADMIN.map((slug) => ({ slug, description: `Use ${slug}.`, held: held.includes(slug) }));
};

const made = new Map<string, Access>();

// accessAs is useAccess's answer for a role, the same object every time.
export function accessAs(role: string | readonly Permission[]): Access {
    const key = String(role);
    if (!made.has(key)) made.set(key, toAccess(permissionsOf(role)));
    return made.get(key)!;
}
