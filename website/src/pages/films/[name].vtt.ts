import type { APIRoute, GetStaticPaths } from "astro";
import { allFilms, chapterFile, chaptersOf, type Shown } from "../../lib/films.ts";
import { ZH } from "../../lib/i18n.ts";

export const getStaticPaths = (() => (["en", ZH] as const).flatMap((lang) => allFilms(lang)).filter((film) => film.chapters).map((film) => ({ params: { name: chaptersOf(film.file).slice("/films/".length, -".vtt".length) }, props: film }))) satisfies GetStaticPaths;
export const GET: APIRoute<Shown> = ({ props }) => new Response(chapterFile(props), { headers: { "Content-Type": "text/vtt; charset=utf-8" } });
