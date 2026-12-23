// Who sponsors the project, and on which level, worked out from the payments
// that Open Collective shows to everybody. The levels are a promise of the
// sponsor page (src/i18n/sponsor.*.yaml).
import { cleanLink, cleanName, imageFrom } from "./people.mjs";

/** US dollars a month, the highest first. */
export const LEVELS = [100, 25, 5];
// A card that is charged some days late, or tried again, changes nothing.
const LATE_DAYS = 7;
const RUNNING = ["ACTIVE", "ERROR", "PROCESSING", "PENDING"];

const dayOf = (date) => date.toISOString().slice(0, 10);

/** The same day some months later, or the last day of that month if it is shorter. */
export function addMonths(day, months) {
    const [y, m, d] = day.split("-").map(Number);
    const last = new Date(Date.UTC(y, m - 1 + months + 1, 0)).getUTCDate();
    return dayOf(new Date(Date.UTC(y, m - 1 + months, Math.min(d, last))));
}
const addDays = (day, days) => dayOf(new Date(Date.parse(day) + days * 86_400_000));

/** The time one payment stands for: from its day until, but not on, `until`. In cents a year, so that nothing is rounded. */
export function periodOf({ createdAt, amount, order }) {
    if (amount.currency !== "USD") throw new Error(`a payment in ${amount.currency}`);
    const from = createdAt.slice(0, 10), monthly = order?.frequency === "MONTHLY";
    const end = addMonths(from, monthly ? 1 : 12);
    const goesOn = order && order.frequency !== "ONETIME" && RUNNING.includes(order.status);
    return { from, until: goesOn ? addDays(end, LATE_DAYS) : end, yearly: amount.valueInCents * (monthly ? 12 : 1) };
}

/** What somebody gives on a day: { level: 100, 25, 5 or 0, yearly }, or null when it is over. */
export function levelOn(periods, day) {
    const yearly = periods.filter((p) => p.from <= day && day < p.until).reduce((n, p) => n + p.yearly, 0);
    return yearly > 0 ? { level: LEVELS.find((l) => yearly >= l * 100 * 12) ?? 0, yearly } : null;
}

/** Everybody who gave money, with the periods of their payments. Without a name: { name: "" }. */
export function backers(payments) {
    if (!Array.isArray(payments)) throw new Error("not a list in the answer");
    const found = new Map(), orders = new Set();
    // The newest first: of an order that repeats, only its last payment counts.
    for (const p of [...payments].sort((a, b) => b.createdAt.localeCompare(a.createdAt))) {
        const who = p.fromAccount;
        if (p.isRefund || p.isRefunded || p.isDisputed || !(p.amount.valueInCents > 0) || !/^[\w-]+$/.test(who?.slug ?? "")) continue;
        const name = cleanName(who.name), known = !who.isIncognito && !/^(guest|incognito|anonymous)?$/i.test(name);
        if (!found.has(who.slug)) found.set(who.slug, {
            key: `opencollective:${who.slug}`, id: `opencollective-${who.slug}`,
            name: known ? name : "", link: known ? cleanLink(who.website) : null, source: known ? imageFrom(who.imageUrl) : null,
            periods: [],
        });
        if (p.order && p.order.frequency !== "ONETIME") {
            if (orders.has(p.order.legacyId)) continue;
            orders.add(p.order.legacyId);
        }
        found.get(who.slug).periods.push(periodOf(p));
    }
    return [...found.values()];
}

/** The sponsors of a day in the order of the page, each with `level`, which is null when it is over. */
export function ranked(people, day) {
    const end = (p) => p.periods.map((x) => x.until).sort().at(-1) ?? p.set?.until ?? "";
    return people.map((p) => {
        const set = p.set && day <= p.set.until ? { level: p.set.level, yearly: p.set.level * 1200 } : null;
        return { p, now: set ?? levelOn(p.periods, day) };
    }).sort((a, b) => (b.now?.level ?? -1) - (a.now?.level ?? -1) || (b.now?.yearly ?? 0) - (a.now?.yearly ?? 0) || end(b.p).localeCompare(end(a.p)))
        .map(({ p, now }) => ({ ...p, level: now ? now.level : null }));
}
