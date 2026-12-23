import { getCollection } from "astro:content";
import { shownPosts } from "./blog.ts";
import { feed } from "./feed.ts";
import { type Lang, ZH, inLang } from "./i18n.ts";

/** docPaths are the pages of docs/ in a language, for getStaticPaths. */
export async function docPaths(lang: Lang) {
  const all = await getCollection("docs");
  // In the language where there is a translation, else in English.
  const titles = (version: string) => Object.fromEntries(["en", lang].flatMap((l) => all.filter((p) => p.data.lang === l && p.data.version === version)).map((p) => [p.data.file, p.data.title]));
  return all.filter((p) => p.data.lang === lang).map((page) => ({ params: { slug: page.data.url.replace(/^(\/zh)?\/docs\/|\/$/g, "") }, props: { page, titles: titles(page.data.version) } }));
}

// Without a post there is no list and no feed. Asking an empty collection makes Astro warn.
const postsIn = async (lang: Lang) => {
  const all = shownPosts().length ? await getCollection("blog") : [];
  return shownPosts().flatMap((p) => all.filter((e) => p.data.lang === lang && e.id === p.name));
};

/** The list of posts, which has no slug, and the posts. */
export async function blogPaths(lang: Lang) {
  const posts = await postsIn(lang);
  const pages = [undefined, ...posts].map((post) => ({ params: { slug: post?.data.slug }, props: { posts: posts.map((p) => p.data), post } }));
  return posts.length ? pages : [];
}
export const feedPaths = () => (shownPosts().length ? [{ params: { feed: "atom" } }] : []);
export const blogFeed = async (lang: Lang) => feed({
  title: lang === ZH ? "Platypus 博客" : "Platypus blog", page: inLang(lang, "/blog/"), lang,
  entries: (await postsIn(lang)).map(({ data: p, rendered }) => ({ ...p, html: rendered?.html ?? "" })),
});
