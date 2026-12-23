import { getCollection } from "astro:content";
import { changelogFeed } from "../../lib/changelog.ts";

export const GET = async () => changelogFeed(await getCollection("changelog"), "en");
