// What the caller may do, as the server answers it: permissions of the
// role in the project and of the global role, within a token's scopes.
// It only decides what to offer; the server checks every request.

import { t, translated } from "@/i18n";

export type Permission =
    | "activity:read"
    | "admin:roles"
    | "admin:settings"
    | "admin:users"
    | "alerts:ack"
    | "alerts:manage"
    | "desktops:open"
    | "files:delete"
    | "files:read"
    | "files:write"
    | "hosts:annotate"
    | "hosts:enroll"
    | "hosts:exec"
    | "hosts:logs"
    | "hosts:manage"
    | "hosts:read"
    | "hosts:scan"
    | "hosts:upgrade"
    | "inventory:accept"
    | "inventory:history"
    | "inventory:policy"
    | "inventory:read"
    | "inventory:refresh"
    | "plugins:manage"
    | "plugins:read"
    | "projects:create"
    | "projects:delete"
    | "projects:secrets"
    | "projects:settings"
    | "recordings:read"
    | "recordings:read-input"
    | "rpc:invoke"
    | "tunnels:open";

export interface PermissionAccess {
    slug: string;
    description: string;
    held: boolean;
}

export interface Access {
    // Whether the caller holds one of these; false while that is unknown,
    // so nothing is offered that may have to be taken away again.
    can: (...anyOf: Permission[]) => boolean;
    // "You need permission to …", in the words of the permissions table.
    need: (permission: Permission) => string;
    known: boolean;
    /** The caller sees only the project's hosts with all of these tags; none for every host. */
    hostTags: readonly string[];
    error: unknown;
    refetch: () => unknown;
}

export function toAccess(
    permissions: readonly PermissionAccess[] | undefined,
    { error = null, refetch = () => undefined, hostTags = [] }: Partial<Pick<Access, "error" | "refetch" | "hostTags">> = {},
): Access {
    const held = new Set(permissions?.filter((p) => p.held).map((p) => p.slug));
    return {
        can: (...anyOf) => anyOf.some((p) => held.has(p)),
        need: (permission) => {
            if (!permissions) return t("common:access.checking");
            const description = permissions.find((p) => p.slug === permission)?.description;
            if (!description) return t("common:access.need", { permission });
            const what = translated("common:permissions", permission, description);
            return t("common:access.needTo", { what: `${what[0]!.toLowerCase()}${what.slice(1).replace(/[.。]$/, "")}` });
        },
        known: !!permissions,
        hostTags,
        error,
        refetch,
    };
}

// whyNot is why the caller may not do what takes all of these, or "" if
// they may, or if that is not known yet.
export function whyNot(access: Access | undefined, ...needs: Permission[]): string {
    const missing = access?.known ? needs.find((p) => !access.can(p)) : undefined;
    return missing ? access!.need(missing) : "";
}
