import { getCollection } from "astro:content";
import { shownPosts } from "./blog.ts";
import { feed } from "./feed.ts";
import { type Lang, ZH, inLang } from "./i18n.ts";

/** The titles of the guides of a version by their file: in the language where there is a translation, else in English. */
export async function titlesOf(version: string, lang: Lang) {
  const all = await getCollection("docs", (p) => p.data.version === version);
  return Object.fromEntries(["en", lang].flatMap((l) => all.filter((p) => p.data.lang === l)).map((p) => [p.data.file, p.data.title]));
}

/** docPaths are the pages of docs/ in a language, for getStaticPaths. */
export async function docPaths(lang: Lang) {
  const all = await getCollection("docs");
  return all.filter((p) => p.data.lang === lang).map((page) => ({ params: { slug: page.data.url.replace(/^(\/zh)?\/docs\/|\/$/g, "") }, props: { page } }));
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
