import { AlertTriangle } from "lucide-react";
import { useTranslation } from "react-i18next";

interface Props {
    // loaded is how many entries are on the current page.
    loaded: number;
    // hasMore: the agent returned a cursor, so Next can fetch another
    // page. When false the listing is cut and the agent cannot page
    // (built before #409, or its sys-files-read is too old).
    hasMore: boolean;
}

// IncompleteListingNotice is shown above the listing when the agent
// has no browse snapshots (#414) and the page may not be the whole
// directory: it pages by cursor (previous / next, no total), or it
// cannot page at all and may have cut the listing. Search, sorting and
// selection then run on the current page only, so it says so rather
// than letting "No matches" or a sorted view read as the whole
// directory.
export default function IncompleteListingNotice({ loaded, hasMore }: Props) {
    const { t } = useTranslation("files");
    return (
        <div
            role="status"
            data-testid="files-incomplete-notice"
            className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs"
        >
            <AlertTriangle className="size-3.5 shrink-0 text-amber-600" />
            <div className="min-w-0 flex-1">
                <span className="font-medium">
                    {hasMore
                        ? t("incomplete.cursorOnly")
                        : t("incomplete.cut", { count: loaded, formatted: loaded.toLocaleString("en-US") })}
                </span>{" "}
                <span className="text-muted-foreground">{t("incomplete.scope")}</span>
            </div>
        </div>
    );
}
