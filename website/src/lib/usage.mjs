// What the page of the usage statistics shows, worked out from the totals.
const DAY = 24 * 60 * 60 * 1000;
const COMPARED = 12;
const before = (week, n) => new Date(Date.parse(week) - n * 7 * DAY).toISOString().slice(0, 10);

/** The last week that has totals: the share of each value and what it was
 *  twelve weeks before, and how many of an earlier week still share. Nothing
 *  if there is no such week. */
export function latest(weeks) {
    const last = weeks.at(-1);
    if (!last) return undefined;
    const find = (n) => weeks.find((w) => w.week === before(last.week, n));
    const then = find(COMPARED);
    const share = (w, field, value) => (w.fields[field]?.[value] ?? 0) / w.servers;
    const rows = (field) =>
        Object.keys(last.fields[field])
            .map((value) => ({ value, share: share(last, field, value), before: then && share(then, field, value) }))
            // "other" stands for several values, so it is not one of the ranking.
            .sort((a, b) => (a.value === "other") - (b.value === "other") || b.share - a.share);
    return {
        week: last.week,
        servers: last.servers,
        fields: Object.fromEntries(Object.keys(last.fields).map((name) => [name, rows(name)])),
        stayed: [4, 8].filter((n) => find(n) && last[`stayed_${n}`] !== undefined)
            .map((n) => ({ after: n, week: find(n).week, of: find(n).servers, still: last[`stayed_${n}`] })),
    };
}
