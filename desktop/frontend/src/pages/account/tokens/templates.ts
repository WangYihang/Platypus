import type { AccessLevels } from "@/lib/api";

// Templates choose the permissions of a new token, and nothing else. What
// they give is written out, so an upgrade that adds a permission does not
// change a token made from one.

export const TEMPLATES = ["read", "monitor", "deployFiles", "empty"] as const;
export type Template = (typeof TEMPLATES)[number];

/** The permissions of a template, sorted like those of a document. */
export function wanted(template: Template, { levels }: AccessLevels): string[] {
    const row = (kind: string, change = false) =>
        levels.filter((l) => l.kind === kind).flatMap((l) => [...l.view, ...(change ? l.change : [])]);
    const permissions = {
        read: () => levels.flatMap((l) => l.view),
        // Problems of hosts, such as a service that failed, are inventory.
        monitor: () => [...row("projects"), ...row("hosts"), ...row("inventory")],
        deployFiles: () => [...row("projects"), ...row("hosts"), ...row("files", true)],
        empty: () => [],
    };
    return permissions[template]().sort();
}
