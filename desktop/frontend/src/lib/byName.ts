// One for all: localeCompare with options makes a new one for each comparison,
// 0.3 s for the names of 5,000 hosts and over 20 times as long as with this one.
const names = new Intl.Collator(undefined, { numeric: true });
const texts = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

/** The order of names, in which host-2 is before host-10. */
export const byName = (a: string, b: string): number => names.compare(a, b);
/** The same, with no difference between upper and lower case or accents. */
export const byText = (a: string, b: string): number => texts.compare(a, b);
