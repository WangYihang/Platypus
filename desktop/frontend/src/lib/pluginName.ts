import { translated } from "@/i18n";

const OURS = "com.platypus.";

/** The name of a plugin. One that comes with the server has one in each
 *  language, the same on every system; others keep their own. */
export function pluginName({ id, name }: { id: string; name: string }): string {
    if (!id.startsWith(OURS)) return name;
    return translated("plugins:name", id.slice(OURS.length).replace(/-(linux|darwin|windows)$/, ""), name);
}
