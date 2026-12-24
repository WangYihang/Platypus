import type { PermissionUse } from "@/lib/api";

export interface UseRow {
    permission: string;
    /** Whether the token has it. */
    has: boolean;
    usedAt?: string;
    /** Calls that failed for lack of it, unless it was used after them. */
    refused?: { count: number; at: string };
}

/** How long one must have watched to call a permission superfluous: a job may
 *  run once a month. */
const ENOUGH_DAYS = 32;

/** What the token did with its permissions, and with those it lacks: first the
 *  refused ones, then what it never used, then the latest used. */
export function rowsOf(use: PermissionUse, permissions: readonly string[]): UseRow[] {
    const noted = new Map(use.permissions.map((p) => [p.permission, p]));
    const rows = [...new Set([...permissions, ...noted.keys()])].map((permission): UseRow => {
        const { used_at: usedAt, refused_at: at, refused: count } = noted.get(permission) ?? { refused: 0 };
        const open = at !== undefined && !(usedAt && Date.parse(usedAt) > Date.parse(at));
        return { permission, has: permissions.includes(permission), usedAt, refused: open ? { count, at } : undefined };
    });
    const rank = (r: UseRow) => (r.refused ? 0 : r.usedAt ? 2 : 1);
    const last = (r: UseRow) => Date.parse(r.refused?.at ?? r.usedAt ?? "") || 0;
    return rows.sort((a, b) => rank(a) - rank(b) || last(b) - last(a) || a.permission.localeCompare(b.permission));
}

/** What can be taken off. A token must keep one permission, and one that did
 *  nothing says nothing of what it is for. */
export function superfluous(use: PermissionUse, rows: readonly UseRow[], now = Date.now()): string[] {
    const days = (now - Date.parse(use.since)) / 86_400_000;
    const unused = rows.filter((r) => r.has && !r.usedAt && !r.refused).map((r) => r.permission);
    const some = rows.some((r) => r.has && r.usedAt);
    return days >= ENOUGH_DAYS && some ? unused : [];
}
