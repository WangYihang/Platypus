import { getCollection } from "astro:content";

/** docPaths are the pages of docs/ in a language, for getStaticPaths. */
export async function docPaths(lang: string) {
  const all = await getCollection("docs");
  const titles = (version: string) => Object.fromEntries(all.filter((p) => p.data.lang === "en" && p.data.version === version).map((p) => [p.data.file, p.data.title]));
  return all.filter((p) => p.data.lang === lang).map((page) => ({ params: { slug: page.data.url.replace(/^(\/zh)?\/docs\/|\/$/g, "") }, props: { page, titles: titles(page.data.version) } }));
}
