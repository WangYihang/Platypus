import type { Language } from "@/i18n";
import { websiteURL } from "./docsLinks";
import { slugOf } from "./guideText";

/** A guide under Help, given as its file and heading: "plugins/USERS.md#setting-up-a-marketplace". */
export const helpHref = (to: string) => {
    const [file = "", id] = to.split("#");
    return `/help/${slugOf(file)}${id ? `#${id}` : ""}`;
};

/** The newest text of a guide, by its address below /help/. */
export const websiteGuideURL = (lang: Language, slug: string) => `${websiteURL(lang)}docs/${slug}/`;
