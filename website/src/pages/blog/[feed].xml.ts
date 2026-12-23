import type { APIRoute } from "astro";
import { blogFeed, feedPaths } from "../../lib/paths.ts";

export const getStaticPaths = feedPaths;
export const GET: APIRoute = () => blogFeed("en");
