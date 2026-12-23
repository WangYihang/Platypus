import { getCollection } from "astro:content";
import type { Lang } from "./i18n.ts";

/** docPaths are the pages of docs/ in a language, for getStaticPaths. */
export async function docPaths(lang: Lang) {
  const all = await getCollection("docs");
  // In the language where there is a translation, else in English.
  const titles = (version: string) => Object.fromEntries(["en", lang].flatMap((l) => all.filter((p) => p.data.lang === l && p.data.version === version)).map((p) => [p.data.file, p.data.title]));
  return all.filter((p) => p.data.lang === lang).map((page) => ({ params: { slug: page.data.url.replace(/^(\/zh)?\/docs\/|\/$/g, "") }, props: { page, titles: titles(page.data.version) } }));
}
