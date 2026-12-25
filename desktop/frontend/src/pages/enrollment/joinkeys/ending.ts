import type { JoinKey } from "@/lib/api";

const WEEK = 7 * 24 * 60 * 60 * 1000;

/** What of a good key is nearly over: under a week and a quarter of its time left, or a tenth of its hosts. */
export function ending(k: JoinKey, now = Date.now()): { time: boolean; uses: boolean } {
    if (k.status !== "pending") return { time: false, uses: false };
    const end = k.expires_at ? Date.parse(k.expires_at) : Infinity;
    return {
        time: end - now < Math.min(WEEK, (end - Date.parse(k.created_at)) / 4),
        uses: k.max_uses !== undefined && k.uses >= k.max_uses * 0.9,
    };
}
