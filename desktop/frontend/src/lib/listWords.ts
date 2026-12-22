// listWords joins names as a sentence does: "a, b and c".
export function listWords(items: readonly string[], last: "and" | "or" = "and"): string {
    return items.length < 2 ? (items[0] ?? "") : `${items.slice(0, -1).join(", ")} ${last} ${items[items.length - 1]}`;
}
