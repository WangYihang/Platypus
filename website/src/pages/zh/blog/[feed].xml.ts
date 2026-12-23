import type { APIRoute } from "astro";
import { blogFeed, feedPaths } from "../../../lib/paths.ts";
import { ZH } from "../../../lib/i18n.ts";

export const getStaticPaths = feedPaths;
export const GET: APIRoute = () => blogFeed(ZH);
