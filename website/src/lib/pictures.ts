// The pictures of the web UI, by their name in docs/screenshots. A Chinese page
// gets the one in docs/zh/screenshots, if there is one of that name.
import type { ImageMetadata } from "astro";
import { type Lang, ZH } from "./i18n.ts";
import { must } from "./util.ts";

const all = import.meta.glob<ImageMetadata>("../../../docs/{screenshots,zh/screenshots}/*.webp", { eager: true, import: "default" });
const at = (dir: string, name: string) => all[`../../../docs/${dir}/${name}.webp`];

export const picture = (name: string, lang: Lang): ImageMetadata =>
    must((lang === ZH ? at("zh/screenshots", name) : undefined) ?? at("screenshots", name), `docs/screenshots/${name}.webp`);
