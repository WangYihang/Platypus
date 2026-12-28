// Which films a page shows (data/films.yaml).
import { type Film, readFilms, readRelease } from "./data.ts";
import type { Lang } from "./i18n.ts";

const upTo = (a: string, b: string) => a.localeCompare(b, "en", { numeric: true }) <= 0;

/** All films in this language, each with the guide it belongs to. `tag` is the release that the page is about, if it is about one. */
export function allFilms(lang: Lang, tag?: string, films: Film[] = readFilms(), newest = readRelease().tag) {
    return films.flatMap(({ id, release, on, more, en, zh }) => {
        const words = lang === "en" ? en : zh, [page, heading] = on.split("#");
        return words && upTo(release, newest) && upTo(release, tag ?? newest) ? [{ id, page, more, heading, guide: page === "/" ? more : on, ...words }] : [];
    });
}
/** Those of them at `place`, the first page or a file of docs/. */
export const filmsOn = (place: string, ...which: Parameters<typeof allFilms>) => allFilms(...which).filter((film) => film.page === place);
export type Shown = ReturnType<typeof filmsOn>[number];

/** Where a film goes in the HTML of a guide: below its heading, or before the first section. -1 when the heading is not there. */
export function placeIn(html: string, heading?: string) {
    if (!heading) return html.indexOf("<h2");
    const at = html.indexOf(` id="${heading}"`), end = html.indexOf("</h", at);
    return at < 0 || end < 0 ? -1 : end + "</h2>".length;
}

/** The cover of a film. The first page has a quieter one, a diagram from the film. */
export const posterOf = (file: string, diagram = false) => `/films/${file.replace(/\.mp4$/, diagram ? "-diagram.webp" : ".webp")}`;
/** "1:36" */
export const clock = (seconds: number) => `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
