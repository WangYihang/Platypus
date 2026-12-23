// What the page of the usage statistics shows, worked out from the totals.
import type { UsageWeek } from "./data.ts";

const DAY = 24 * 60 * 60 * 1000;
const COMPARED = 12;
const before = (week: string, n: number) => new Date(Date.parse(week) - n * 7 * DAY).toISOString().slice(0, 10);
const share = (w: UsageWeek, field: string, value: string) => (w.fields[field]?.[value] ?? 0) / w.servers;

/** The last week that has totals: the share of each value and what it was
 *  twelve weeks before, and how many of an earlier week still share. Nothing
 *  if there is no such week. */
export function latest(weeks: UsageWeek[]) {
    const last = weeks.at(-1);
    if (!last) return undefined;
    const find = (n: number) => weeks.find((w) => w.week === before(last.week, n));
    const then = find(COMPARED);
    const rows = (field: string, values: Record<string, number>) =>
        Object.keys(values)
            .map((value) => ({ value, share: share(last, field, value), before: then && share(then, field, value) }))
            // "other" stands for several values, so it is not one of the ranking.
            .sort((a, b) => Number(a.value === "other") - Number(b.value === "other") || b.share - a.share);
    return {
        week: last.week,
        servers: last.servers,
        fields: Object.fromEntries(Object.entries(last.fields).map(([field, values]) => [field, rows(field, values)])),
        stayed: ([4, 8] as const).flatMap((n) => {
            const first = find(n), still = last[`stayed_${n}`];
            return first && still !== undefined ? [{ after: n, week: first.week, of: first.servers, still }] : [];
        }),
    };
}
