import type { Host } from "../world/host";
import { linuxIn } from "../world/world";
import type { Call } from "./server";

/** The values of a filter: given more than once, or with commas between them. */
export const valuesOf = (query: URLSearchParams, name: string) => query.getAll(name).flatMap((v) => v.split(",")).filter(Boolean);

/** Whether a filter lets this through. */
export function lets(query: URLSearchParams, name: string, ...values: (string | undefined)[]): boolean {
    const asked = valuesOf(query, name);
    return asked.length === 0 || asked.some((a) => values.includes(a));
}

/** Whether one of the texts has the one searched for. */
export function has(query: URLSearchParams, ...texts: (string | undefined)[]): boolean {
    const q = (query.get("q") ?? "").trim().toLowerCase();
    return texts.some((t) => t?.toLowerCase().includes(q)) || !q;
}

/** A page of a list; the cursor is where the next one begins. */
export function page<T>(all: T[], query: URLSearchParams, usual = 50): { items: T[]; total: number; next_cursor?: string } {
    const from = Number(query.get("cursor") ?? query.get("offset")) || 0;
    const to = from + (Number(query.get("limit")) || usual);
    return { items: all.slice(from, to), total: all.length, ...(to < all.length && { next_cursor: String(to) }) };
}

/** The hosts of the project that a search in collected data asks for: all without a choice. */
export const chosenHosts = ({ at, query }: Pick<Call, "at" | "query">): Host[] => linuxIn(at.project).filter((h) => !query.has("host") || query.getAll("host").includes(h.id));

/** Whether a time in Unix seconds is within since and until. */
export const within = (query: URLSearchParams, at: number) => at >= (Number(query.get("since")) || 0) && at <= (Number(query.get("until")) || Infinity);
