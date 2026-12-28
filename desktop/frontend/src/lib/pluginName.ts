import { translated, word } from "@/i18n";

const OURS = "com.platypus.";
const family = (id: string) => id.slice(OURS.length).replace(/-(linux|darwin|windows)$/, "");

/** The name of a plugin. One that comes with the server has a
 *  short one in each language, the same on every system; others keep their own. */
export function pluginName({ id, name }: { id: string; name: string }): string {
    if (!id.startsWith(OURS)) return name;
    return word("plugins:name", family(id), name);
}

/** What a plugin does. Those that one chooses to install are described in each language. */
export const pluginAbout = ({ id, description = "" }: { id: string; description?: string }): string =>
    id.startsWith(OURS) ? translated("plugins:about", family(id), description) : description;
