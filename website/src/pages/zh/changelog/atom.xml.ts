import { getCollection } from "astro:content";
import { changelogFeed } from "../../../lib/changelog.ts";
import { ZH } from "../../../lib/i18n.ts";

export const GET = async () => changelogFeed(await getCollection("changelog"), ZH);
