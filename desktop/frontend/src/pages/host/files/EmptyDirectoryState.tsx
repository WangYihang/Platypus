import { FilePlus, FolderPlus, FolderX, SearchX, Upload } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

interface Props {
    // hasFilter narrows the empty state from "this directory has no
    // files" to "your filter elided everything" — the CTA we offer
    // changes accordingly. Without this distinction operators waste
    // time wondering why a directory they know is full reads as
    // empty.
    hasFilter: boolean;
    onClearFilter: () => void;
    // Undefined when the caller may not add files.
    create?: { onNewFile: () => void; onNewFolder: () => void; onUploadHere: () => void };
}

export default function EmptyDirectoryState({
    hasFilter,
    onClearFilter,
    create,
}: Props) {
    const t = useT();
    if (hasFilter) {
        return (
            <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center text-sm">
                <SearchX className="size-10 text-muted-foreground/40" />
                <div>
                    <div className="font-medium">{t("files:empty.noMatch")}</div>
                    <div className="mt-1 text-xs text-muted-foreground">
                        {t("files:empty.noMatchHint")}
                    </div>
                </div>
                <Button size="sm" variant="outline" onClick={onClearFilter}>
                    {t("files:actions.clearFilter")}
                </Button>
            </div>
        );
    }
    return (
        <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center text-sm">
            <FolderX className="size-10 text-muted-foreground/40" />
            <div>
                <div className="font-medium">{t("files:empty.title")}</div>
                {create && (
                    <div className="mt-1 text-xs text-muted-foreground">{t("files:empty.hint")}</div>
                )}
            </div>
            {create && (
                <div className="flex flex-wrap items-center justify-center gap-2">
                    <Button size="sm" variant="outline" onClick={create.onNewFolder}>
                        <FolderPlus className="size-3.5" />
                        {t("files:actions.newFolder")}
                    </Button>
                    <Button size="sm" variant="outline" onClick={create.onNewFile}>
                        <FilePlus className="size-3.5" />
                        {t("files:actions.newFile")}
                    </Button>
                    <Button size="sm" variant="outline" onClick={create.onUploadHere}>
                        <Upload className="size-3.5" />
                        {t("files:actions.upload")}
                    </Button>
                </div>
            )}
        </div>
    );
}
