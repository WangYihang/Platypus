import { defineCollection } from "astro:content";
import { docsLoader } from "./lib/docs.ts";
import { changelogLoader } from "./lib/changelog.ts";

export const collections = { docs: defineCollection({ loader: docsLoader }), changelog: defineCollection({ loader: changelogLoader }) };
