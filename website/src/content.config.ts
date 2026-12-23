import { defineCollection } from "astro:content";
import { blogLoader } from "./lib/blog.ts";
import { docsLoader } from "./lib/docs.ts";
import { changelogLoader } from "./lib/changelog.ts";

export const collections = { blog: defineCollection({ loader: blogLoader }), docs: defineCollection({ loader: docsLoader }), changelog: defineCollection({ loader: changelogLoader }) };
