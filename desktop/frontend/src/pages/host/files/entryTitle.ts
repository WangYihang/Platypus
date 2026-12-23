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

// The text of <EntryTooltip> for a `title`, which the grid uses: the tooltip does not go
// together with the context menu's `asChild` there. Safari shows it in one line.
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
