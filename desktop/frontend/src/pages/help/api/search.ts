import type { Group, Operation } from "@/lib/apiReference";

const MOST = 30;

/** The routes that have every word in their title, name, path or group, those with all of them in the title first. */
export function searchRoutes(groups: readonly Group[], query: string): { group: Group; op: Operation }[] {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    const has = (text: string) => words.every((w) => text.toLowerCase().includes(w));
    const found = groups.flatMap((group) => group.operations.map((op) => ({ group, op }))).filter(({ group, op }) => has([op.title, op.id, op.method, op.path, group.title].join("\n")));
    return [...found.filter(({ op }) => has(op.title)), ...found.filter(({ op }) => !has(op.title))].slice(0, MOST);
}
