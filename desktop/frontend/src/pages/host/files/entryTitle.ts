import dayjs from "dayjs";

import type { FileEntryDTO } from "../../../platform/App.web";
import { humanize } from "../../../lib/format";
import { fromNow } from "../../../lib/time";
import { extKeyOf } from "./fileIcons";
import { formatModeDetail, hasModes } from "./paths";
import { t } from "@/i18n";

export function entryKind(entry: FileEntryDTO): string {
    if (entry.isDir) return t("files:entry.folder");
    if (entry.isSymlink) return t("files:entry.link");
    const ext = extKeyOf(entry.name);
    return ext ? t("files:entry.fileOf", { type: ext.toUpperCase() }) : t("files:entry.file");
}

// entryTitleText renders the same metadata bundle as <EntryTooltip>
// into a multi-line plain-text string suitable for an HTMLElement's
// `title` attribute. Used by the grid view, where wrapping a Radix
// Tooltip around the per-tile context-menu trigger doesn't compose
// cleanly with `asChild`. The list view uses the richer Radix
// tooltip directly because its cell renders a plain <div>.
//
// Tradeoff: native browser tooltips don't honour styling and only
// some browsers respect newlines (Chrome and Firefox do; Safari
// flattens them to spaces). We accept that — the alternative is
// re-architecting the per-row context menu which would touch a lot
// of unrelated code.
export function entryTitleText(entry: FileEntryDTO, fullPath: string): string {
    const space = t("common:space");
    const lines: string[] = [];
    lines.push(fullPath);
    lines.push(entryKind(entry));
    if (!entry.isDir) {
        lines.push(t("files:entry.size") + space + humanize(entry.size));
    }
    if (hasModes(fullPath)) lines.push(t("files:entry.mode") + space + formatModeDetail(entry));
    if (entry.modTimeUnix) {
        const m = dayjs(entry.modTimeUnix / 1_000_000);
        lines.push(
            `${t("files:entry.modified")}${space}${m.format("YYYY-MM-DD HH:mm:ss")} (${fromNow(m.toDate())})`,
        );
    }
    if (entry.isSymlink && entry.symlinkTarget) {
        lines.push(`→ ${entry.symlinkTarget}`);
    }
    if (entry.mime && !entry.isDir) {
        lines.push(`MIME: ${entry.mime}`);
    }
    return lines.join("\n");
}
