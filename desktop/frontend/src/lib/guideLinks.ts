import type { Language } from "@/i18n";
import { GUIDES, type Guide, docsPath } from "./docsLinks";
import { websiteURL } from "./siteLinks";

/** A guide on the website, for a version. */
export const guideURL = (guide: Guide, lang: Language, version: string | undefined) => `${websiteURL(lang)}${docsPath(version)}/${GUIDES[guide]}`;

/** The newest text of a guide, by its address below /help/. */
export const newestGuideURL = (lang: Language, slug: string) => `${websiteURL(lang)}${docsPath(undefined)}/${slug}/`;

/** A guide under Help, which is that of the version that runs. */
export const helpPath = (guide: Guide) => `/help/${GUIDES[guide].replace(/\/(?=#|$)/, "")}`;
