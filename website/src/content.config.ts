import { defineCollection } from "astro:content";
import { docsLoader } from "./lib/docs.mjs";
import { changelogLoader } from "./lib/changelog.mjs";

export const collections = { docs: defineCollection({ loader: docsLoader }), changelog: defineCollection({ loader: changelogLoader }) };
