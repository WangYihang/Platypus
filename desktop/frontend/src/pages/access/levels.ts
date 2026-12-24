import type { AccessLevel, AccessLevels } from "@/lib/api";

export type Choice = "none" | "view" | "change" | "custom";

/** Every permission of this server. */
export function allPermissions(levels: AccessLevels): string[] {
    const rows = levels.levels.flatMap((l) => [...l.view, ...l.change]);
    return [...rows, ...levels.one_by_one, ...levels.server, ...levels.unused].sort();
}

/** What a choice gives: only what the caller holds, since they cannot give
 *  more. */
export function given(level: AccessLevel, choice: "view" | "change", held: ReadonlySet<string>): string[] {
    const all = choice === "view" ? level.view : [...level.view, ...level.change];
    return all.filter((p) => held.has(p));
}

/** The choices of a row that differ and give something. */
export function choices(level: AccessLevel, held: ReadonlySet<string>): { choice: "view" | "change"; possible: boolean }[] {
    const view = given(level, "view", held).length;
    const change = given(level, "change", held).length;
    return [
        ...(level.view.length ? [{ choice: "view" as const, possible: view > 0 }] : []),
        ...(level.change.length ? [{ choice: "change" as const, possible: change > view }] : []),
    ];
}

/** Which choice the permissions of a document are, for one row. */
export function chosen(level: AccessLevel, permissions: readonly string[], held: ReadonlySet<string>): Choice {
    const row = [...level.view, ...level.change];
    const on = row.filter((p) => permissions.includes(p));
    if (on.length === 0) return "none";
    const same = (list: readonly string[]) => list.length === on.length && list.every((p) => on.includes(p));
    if (same(level.view) || same(given(level, "view", held))) return "view";
    if (same(row) || same(given(level, "change", held))) return "change";
    return "custom";
}

/** The permissions with those of one row replaced. */
export function withRow(level: AccessLevel, permissions: readonly string[], row: readonly string[]): string[] {
    const rest = permissions.filter((p) => !level.view.includes(p) && !level.change.includes(p));
    return [...rest, ...row].sort();
}

export function toggled(permissions: readonly string[], permission: string, on: boolean): string[] {
    const rest = permissions.filter((p) => p !== permission);
    return on ? [...rest, permission].sort() : rest;
}
