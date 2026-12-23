import { getCollection } from "astro:content";
import { feed } from "../../../lib/changelog.ts";
import { ZH } from "../../../lib/i18n.ts";
import { SITE } from "../../../../site.config.ts";

export const GET = async () => new Response(feed(await getCollection("changelog"), ZH, SITE), { headers: { "Content-Type": "application/atom+xml" } });
