// Which films a page shows (data/films.yaml).
import { type Film, readFilms, readRelease } from "./data.ts";
import { inLang, type Lang, ZH } from "./i18n.ts";
import { upTo } from "./util.ts";

/** All films in this language, each with the guide it belongs to. `video` names it on the video server, for each language by itself: they differ in length. `tag` is the release that the page is about, if it is about one. */
export function allFilms(lang: Lang, tag?: string, films: Film[] = readFilms(), newest = readRelease().tag) {
    return films.flatMap(({ id, release, on, more, replaced_by, en, zh }) => {
        const words = lang === "en" ? en : zh, [page, heading] = on.split("#");
        return words && upTo(release, newest) && upTo(release, tag ?? newest) ? [{ id, video: `${id}-${lang === ZH ? "zh" : "en"}`, page, more, replaced_by, heading, guide: page === "/" ? more : on, ...words }] : [];
    });
}
/** Those on the page of all films: without the replaced ones, whose ids the other film has in `instead`. */
export function listed(...which: Parameters<typeof allFilms>) {
    const films = allFilms(...which);
    return films.filter((film) => !film.replaced_by).map((film) => ({ ...film, instead: films.filter((x) => x.replaced_by === film.id).map(({ id }) => id) }));
}
/** Those of them at `place`, the first page or a file of docs/. */
export const filmsOn = (place: string, ...which: Parameters<typeof allFilms>) => allFilms(...which).filter((film) => film.page === place && !film.only_listed);
export type Shown = ReturnType<typeof filmsOn>[number];

/** What /videos.json tells the video server, which keeps reactions for these films only. A replaced film has its address on the page of all films too. */
export const videoList = (films?: Film[], newest?: string) =>
    (["en", ZH] as const).flatMap((lang) => allFilms(lang, undefined, films, newest).map(({ id, video, title, seconds }) => ({ id: video, title, page: `${inLang(lang, "/videos/")}#${id}`, seconds })));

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
