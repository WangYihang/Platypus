// How the first page and the sponsor page show sponsors beside each other.
import type { Person, Sponsor } from "./data.ts";
import type { Words } from "./words.ts";

/** Somebody in People.astro: with a line below the name, an icon in place of the letter, the ring of 5 USD a month, or what they did. */
export type Shown = Person & { note?: string | undefined; icon?: boolean; ring?: boolean; did?: string | undefined };

/** Everybody with a name, the past ones with their years, then those without a name as one. Only 5 USD a month give a link here. */
export function shownAs(sponsors: Sponsor[], t: Words<"sponsor">["sponsors"]): Shown[] {
    const named = sponsors.filter((s) => s.name), unnamed = sponsors.length - named.length;
    const years = ([from, to]: [string, string]) => (from === to ? t.year : t.years).replace("[from]", from).replace("[to]", to);
    return [
        ...named.map((s) => ({ ...s, link: s.level === 5 ? s.link : null, ring: s.level === 5, note: s.level === null && s.years ? years(s.years) : undefined })),
        ...(unnamed ? [{ id: "no-name", name: t.unnamed, link: null, picture: null, icon: true, note: unnamed > 1 ? t.people.replace("[n]", String(unnamed)) : undefined }] : []),
    ];
}
