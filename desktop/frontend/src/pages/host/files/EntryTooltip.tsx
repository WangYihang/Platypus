import { ReactNode } from "react";
import dayjs from "dayjs";

import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { FileEntryDTO } from "../../../platform/App.web";
import { humanize } from "../../../lib/format";
import { fromNow } from "../../../lib/time";
import { formatModeDetail, hasModes } from "./paths";
import { entryKind } from "./entryTitle";
import { useT } from "@/i18n";

interface Props {
    entry: FileEntryDTO;
    fullPath: string;
    children: ReactNode;
    // The list view's tooltip points right (sibling rows are
    // vertically adjacent so a top/bottom side would clip the
    // cursor). The grid view's points up so the tile below stays
    // legible. Default `right` is sane for the list path.
    side?: "top" | "right" | "bottom" | "left";
}

// Path, permissions, size and time of an entry. The delay keeps it from flashing while the
// pointer passes over the list.
export default function EntryTooltip({ entry, fullPath, children, side = "right" }: Props) {
    const t = useT();
    const kind = entryKind(entry);
    const mtime = entry.modTimeUnix
        ? dayjs(entry.modTimeUnix / 1_000_000)
        : null;
    return (
        <Tooltip delayDuration={300}>
            <TooltipTrigger asChild>{children}</TooltipTrigger>
            <TooltipContent
                side={side}
                align="start"
                className="max-w-xs space-y-0.5 p-2 text-xs font-normal leading-snug"
            >
                <div className="break-all font-mono">{fullPath}</div>
                <div className="text-xs opacity-80">{kind}</div>
                {!entry.isDir && (
                    <div>
                        <span className="opacity-60">{t("files:entry.size")}</span>{t("common:space")}
                        {humanize(entry.size)}
                    </div>
                )}
                {hasModes(fullPath) && (
                    <div>
                        <span className="opacity-60">{t("files:entry.mode")}</span>{t("common:space")}
                        <span className="font-mono">{formatModeDetail(entry)}</span>
                    </div>
                )}
                {mtime && (
                    <div>
                        <span className="opacity-60">{t("files:entry.modified")}</span>{t("common:space")}
                        {mtime.format("YYYY-MM-DD HH:mm:ss")}{" "}
                        <span className="opacity-60">({fromNow(mtime.toDate())})</span>
                    </div>
                )}
                {entry.isSymlink && entry.symlinkTarget && (
                    <div>
                        <span className="opacity-60">→</span>{" "}
                        <span className="break-all font-mono">{entry.symlinkTarget}</span>
                    </div>
                )}
                {entry.mime && !entry.isDir && (
                    <div>
                        <span className="opacity-60">MIME:</span>{" "}
                        <span className="font-mono">{entry.mime}</span>
                    </div>
                )}
            </TooltipContent>
        </Tooltip>
    );
}
