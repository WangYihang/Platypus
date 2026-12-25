import type { ReactNode } from "react";

export interface Command {
    id: string;
    group: string;
    label: string;
    // Shown on the right.
    hint?: string;
    // Found, not shown.
    keywords?: string;
    icon?: ReactNode;
    // Where the user is now.
    current?: boolean;
    run: () => void;
}

// How well a command fits what was typed; 0 hides it. What the label
// starts with counts most, and every word has to be found somewhere.
function score(c: Command, query: string, words: string[]): number {
    const label = c.label.toLowerCase();
    if (label === query) return 5;
    if (label.startsWith(query)) return 4;
    if (new RegExp(`(^|[^a-z0-9])${query.replace(/[^\w]/g, "\\$&")}`).test(label)) return 3;
    // "cache ssh" is the page SSH of that host rather than its SSH tools.
    if (words.every((w) => label.includes(w))) return label.endsWith(` ${words.at(-1)}`) ? 2.5 : 2;
    const all = `${label} ${c.hint ?? ""} ${c.keywords ?? ""} ${c.group}`.toLowerCase();
    return words.every((w) => all.includes(w)) ? 1 : 0;
}

// rankCommands is the commands that fit query, best first. Equal ones keep
// their order.
export function rankCommands(commands: readonly Command[], query: string): Command[] {
    const q = query.trim().toLowerCase();
    if (!q) return [...commands];
    const words = q.split(/\s+/);
    return commands
        .map((c) => ({ c, s: score(c, q, words) }))
        .filter(({ s }) => s > 0)
        .sort((a, b) => b.s - a.s)
        .map(({ c }) => c);
}
