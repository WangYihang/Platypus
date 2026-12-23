import { getCollection } from "astro:content";
import { feed } from "../../lib/changelog.mjs";
import { SITE } from "../../../site.config.mjs";

export const GET = async () => new Response(feed(await getCollection("changelog"), "en", SITE), { headers: { "Content-Type": "application/atom+xml" } });
