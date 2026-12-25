import type { PreparedPlugin } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { pluginName } from "@/lib/pluginName";
import { duration, formatSeconds } from "@/lib/time";
import { t, word } from "@/i18n";

// The words for what happens to the plugins of a host. They need the texts
// "plugins" and "prepare".

/** From here on a plugin takes a moment on a slow line, and its size says why. */
const BIG = 500_000;

export const nameOf = (pluginID: string) => pluginName({ id: pluginID, name: pluginID });

/** "Preparing" in one line: the step, the plugin with its version, and the size of a big one. */
export function stepText(p: PreparedPlugin): string {
    const what = [nameOf(p.plugin_id), p.version, p.bytes >= BIG && formatBytes(p.bytes)].filter(Boolean).join(" ");
    return t(`prepare:now.${p.state}`, { what });
}

/** Why a plugin could not be installed. */
export function reasonOf({ code = "", error = "" }: Pick<PreparedPlugin, "code" | "error">): string {
    const why = error.includes("no space left on device") ? "no_space" : code;
    return word("prepare:reason", why, t("prepare:reason.other"));
}

/** What failed in a sentence: the first one, and how many more there are. */
export function failedText(failures: readonly PreparedPlugin[]): string | undefined {
    const [first, ...others] = failures;
    if (!first) return undefined;
    const said = { name: nameOf(first.plugin_id), reason: reasonOf(first) };
    return others.length > 0 ? t("prepare:failedMany", { ...said, count: others.length }) : t("prepare:failedOne", said);
}

/** How long something took. */
export function lasted(ms: number): string {
    if (ms < 50) return t("prepare:short");
    return ms < 60_000 ? duration("s", Number((ms / 1000).toFixed(1))) : formatSeconds(Math.round(ms / 1000));
}
