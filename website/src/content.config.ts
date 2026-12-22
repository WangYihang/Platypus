import { defineCollection } from "astro:content";
import { docsLoader } from "./lib/docs.mjs";

export const collections = { docs: defineCollection({ loader: docsLoader }) };
