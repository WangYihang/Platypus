// Text for a value of unknown type. String(v) would give "[object Object]", which a form
// field would then save; objects and arrays become JSON.
export function leafText(v: unknown): string {
    if (v === null || v === undefined) return "";
    if (typeof v === "string") return v;
    if (typeof v === "number" || typeof v === "boolean" || typeof v === "bigint") {
        return String(v);
    }
    try {
        return JSON.stringify(v) ?? "";
    } catch {
        // Circular, or a BigInt nested somewhere JSON.stringify chokes
        // on. Nothing readable to offer, so say nothing.
        return "";
    }
}
