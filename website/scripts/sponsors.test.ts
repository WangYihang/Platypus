import assert from "node:assert/strict";
import { test } from "node:test";
import { load } from "js-yaml";
import { read } from "../src/lib/data.ts";
import { LEVELS, type Payment, addMonths, backers, levelOn, ranked, yearsOf } from "./sponsors.ts";

let id = 0;
const pay = (slug: string, day: string, dollars: number, frequency = "MONTHLY", status = frequency === "ONETIME" ? "PAID" : "ACTIVE", more: Partial<Payment> = {}): Payment => ({
    createdAt: `${day}T10:00:00Z`, isRefund: false, isRefunded: false, isDisputed: false, amount: { valueInCents: dollars * 100, currency: "USD" },
    order: { legacyId: ++id, status, frequency }, fromAccount: { slug, name: slug, isIncognito: false, website: null, imageUrl: null }, ...more,
});
/** The level of one person on a day, null when it is over. */
const level = (payments: Payment[], day: string) => levelOn(backers(payments)[0]?.periods ?? [], day)?.level ?? null;

test("months end where the calendar says", () => {
    assert.equal(addMonths("2027-01-31", 1), "2027-02-28");
    assert.equal(addMonths("2028-02-29", 12), "2029-02-28");
    assert.equal(addMonths("2027-12-15", 1), "2028-01-15");
});

test("the texts have every level, and no sum of money", () => {
    for (const lang of ["en", "zh"]) {
        const text = read(`website/src/i18n/sponsor.${lang}.yaml`);
        const { levels } = load(text) as { levels: { items: unknown[] } };
        // The last one is for less than the lowest level.
        assert.equal(levels.items.length, LEVELS.length + 1);
        assert.doesNotMatch(text, /USD|dollar|美元|\$\s?\d/i);
    }
});

test("the three levels, and less", () => {
    for (const [dollars, want] of [[250, 100], [100, 100], [99.99, 25], [25, 25], [24.99, 5], [5, 5], [4.99, 0], [1, 0]] as const) assert.equal(level([pay("a", "2027-01-10", dollars)], "2027-01-20"), want, `${dollars}`);
});

test("a one-off donation counts for 12 months, to the day", () => {
    const p = [pay("a", "2027-03-05", 300, "ONETIME")];
    assert.equal(level(p, "2027-03-04"), null);
    assert.equal(level(p, "2027-03-05"), 25);
    assert.equal(level(p, "2028-03-04"), 25);
    assert.equal(level(p, "2028-03-05"), null);
    assert.equal(level([pay("a", "2027-03-05", 299.99, "ONETIME")], "2027-03-05"), 5);
    assert.equal(level([pay("a", "2027-03-05", 60, "ONETIME")], "2027-03-05"), 5);
});

test("funds added by the host have no order and count like a one-off donation", () => {
    assert.equal(level([pay("a", "2027-03-05", 1200, "ONETIME", "PAID", { order: null })], "2027-12-01"), 100);
});

test("a yearly payment is divided by 12", () => {
    const yearly = (status: string) => [pay("a", "2027-03-05", 1200, "YEARLY", status)];
    assert.equal(level(yearly("ACTIVE"), "2028-03-04"), 100);
    assert.equal(level(yearly("ACTIVE"), "2028-03-11"), 100); // late
    assert.equal(level(yearly("ACTIVE"), "2028-03-12"), null);
    assert.equal(level(yearly("CANCELLED"), "2028-03-05"), null);
});

test("a monthly payment: late, cancelled, paused", () => {
    const monthly = (status: string) => [pay("a", "2027-03-14", 25, "MONTHLY", status)];
    assert.equal(level(monthly("ACTIVE"), "2027-04-20"), 25);
    assert.equal(level(monthly("ERROR"), "2027-04-20"), 25);
    assert.equal(level(monthly("ACTIVE"), "2027-04-21"), null);
    for (const status of ["CANCELLED", "PAUSED", "EXPIRED"]) {
        assert.equal(level(monthly(status), "2027-04-13"), 25);
        assert.equal(level(monthly(status), "2027-04-14"), null);
    }
});

test("the months of one order are not added up, two orders are", () => {
    const first = pay("a", "2027-03-14", 25), again = { ...pay("a", "2027-04-14", 25), order: first.order };
    assert.equal(level([first, again], "2027-04-15"), 25);
    const more = { ...again, amount: { valueInCents: 10000, currency: "USD" } };
    assert.equal(level([more, first], "2027-04-15"), 100); // whatever the order of the answer
    assert.equal(level([pay("a", "2027-03-14", 20), pay("a", "2027-03-01", 60, "ONETIME")], "2027-03-15"), 25);
});

test("the years are those of the first and the last payment", () => {
    const first = pay("a", "2021-07-14", 4, "MONTHLY", "CANCELLED"), last = { ...first, createdAt: "2024-12-14T10:00:00Z" };
    const [a] = backers([last, { ...first, createdAt: "2022-01-14T10:00:00Z" }, first, { ...first, createdAt: "2020-07-14T10:00:00Z", isRefunded: true }]);
    assert.equal(a?.since, "2021-07-14");
    assert.deepEqual(a?.periods, [{ from: "2024-12-14", until: "2025-01-14", yearly: 4800 }]);
    assert.deepEqual(yearsOf(a), ["2021", "2024"]);
    assert.equal(yearsOf({ periods: [] }), null);
});

test("refunds and disputes do not count", () => {
    for (const more of [{ isRefunded: true }, { isRefund: true }, { isDisputed: true }]) assert.deepEqual(backers([pay("a", "2027-03-14", 25, "MONTHLY", "ACTIVE", more)]), []);
    // The refunded month goes, the one before it stays.
    const first = pay("a", "2027-03-14", 25), again = { ...pay("a", "2027-04-10", 25), order: first.order, isRefunded: true };
    assert.equal(level([first, again], "2027-04-12"), 25);
    assert.throws(() => backers([pay("a", "2027-03-14", 25, "MONTHLY", "ACTIVE", { amount: { valueInCents: 1, currency: "EUR" } })]), /EUR/);
});

test("somebody without a name has no picture and no link", () => {
    const who = { slug: "x", website: "https://example.com", imageUrl: "https://images.opencollective.com/x/0123abc/avatar/192.png" };
    for (const a of [{ name: "Guest" }, { name: "Incognito" }, { name: "" }, { name: null }, { name: "\u200b" }, { name: "Real Name", isIncognito: true }]) {
        const [p] = backers([pay("x", "2027-03-14", 25, "MONTHLY", "ACTIVE", { fromAccount: { ...who, ...a } })]);
        assert.deepEqual([p?.name, p?.link, p?.source], ["", null, null]);
    }
    assert.equal(backers([pay("x", "2027-03-14", 25, "MONTHLY", "ACTIVE", { fromAccount: { ...who, name: "A" } })])[0]?.link, "https://example.com/");
});

test("the highest level first, the most money first in it, then the past ones", () => {
    const people = backers([pay("old", "2021-01-01", 900), pay("older", "2020-01-01", 900), pay("five", "2027-03-01", 5), pay("big", "2027-03-01", 100), pay("biggest", "2027-03-01", 400), pay("one", "2027-03-01", 1)]);
    const byHand = { name: "by-hand", periods: [], set: { level: 25, until: "2027-03-20" } };
    const order = (day: string) => ranked([byHand, ...people], day).map((p) => [p.name, p.level]);
    assert.deepEqual(order("2027-03-20"), [["biggest", 100], ["big", 100], ["by-hand", 25], ["five", 5], ["one", 0], ["old", null], ["older", null]]);
    assert.equal(Object.fromEntries(order("2027-03-21"))["by-hand"], null);
});
