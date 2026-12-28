import { language, translated, word } from "@/i18n";

const OURS = "com.platypus.";
const family = (id: string) => id.slice(OURS.length).replace(/-(linux|darwin|windows)$/, "");

/** What a plugin by others says of itself in other languages, by code. */
type Translations = Record<string, { name?: string; description?: string }>;

/** "zh" for zh-CN: how a plugin names the language of the page. */
export const pluginLanguage = () => language().slice(0, 2);

const inOwnWords = (translations?: Translations) => translations?.[pluginLanguage()];

/** The name of a plugin. One that comes with the server has a
 *  short one in each language, the same on every system; others bring their own. */
export function pluginName({ id, name, translations }: { id: string; name: string; translations?: Translations }): string {
    if (!id.startsWith(OURS)) return inOwnWords(translations)?.name || name;
    return word("plugins:name", family(id), name);
}

/** What a plugin does. Of ours, those that one chooses to install are described in each language. */
export const pluginAbout = ({ id, description = "", translations }: { id: string; description?: string; translations?: Translations }): string =>
    id.startsWith(OURS) ? translated("plugins:about", family(id), description) : inOwnWords(translations)?.description || description;
