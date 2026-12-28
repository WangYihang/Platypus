// Small helpers for the scripts, the pages and the browser.

/** The value, or an error that says what is missing. */
export function must<T>(value: T | undefined | null, what: string): T {
    if (value === undefined || value === null) throw new Error(`${what} is missing`);
    return value;
}
/** What an object has under any text, if it has something there. */
export const at = <T>(of: Readonly<Record<string, T>>, key: string): T | undefined => (Object.hasOwn(of, key) ? of[key] : undefined);
/** What something unknown has under a key, if it is an object. */
export const inside = (of: unknown, key: string): unknown => (typeof of === "object" && of !== null ? new Map<string, unknown>(Object.entries(of)).get(key) : undefined);
/** The keys of an object, with their types. */
export const keys = <T extends object>(of: T) => Object.keys(of).filter((k): k is Extract<keyof T, string> => k in of);
export const unique = <T>(list: Iterable<T>): T[] => [...new Set(list)];
/** One or several, or none, as a list. */
export const listOf = <T>(value: T | T[] | undefined): T[] => (value === undefined ? [] : Array.isArray(value) ? value : [value]);
/** Whether the version a is b, or older. */
export const upTo = (a: string, b: string): boolean => a.localeCompare(b, "en", { numeric: true }) <= 0;
/** What was thrown, in words. */
export const reason = (e: unknown): string => (e instanceof Error ? e.message : String(e));
/** The first letter of a name, for somebody without a picture. */
export const initial = (name: string): string => ([...name][0] ?? "").toUpperCase();
