import { Suspense } from "react";
import { Eye, Pencil, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { FileEntryDTO } from "@/platform/App.web";

import { joinPath } from "./paths";
import { pickViewerKind } from "./viewerKind";
import StateView from "@/components/StateView";
import { lazyPart } from "@/components/lazyPart";
import { useT, withTexts } from "@/i18n";

// Lazy-loaded so CodeMirror's ~300 KiB payload doesn't land unless a file is opened.
const FileEditor = lazyPart(withTexts(() => import("./FileEditor"), "files", "transfers"));
const FileViewerPaged = lazyPart(withTexts(() => import("./FileViewerPaged"), "files", "transfers"));
const ImageViewer = lazyPart(withTexts(() => import("./ImageViewer"), "files", "transfers"));
const PdfViewer = lazyPart(withTexts(() => import("./PdfViewer"), "files", "transfers"));
const MediaViewer = lazyPart(withTexts(() => import("./MediaViewer"), "files", "transfers"));
const MarkdownViewer = lazyPart(withTexts(() => import("./MarkdownViewer"), "files", "transfers"));

// Files larger than 5 MiB use the paged read-only viewer; smaller files load
// whole into CodeMirror.
const SMALL_FILE_LIMIT = 5 * 1024 * 1024;

interface Props {
    entry: FileEntryDTO | null;
    canToggleEdit: boolean;
    previewKind: ReturnType<typeof pickViewerKind> | null;
    editMode: boolean;
    setEditMode: (fn: (v: boolean) => boolean) => void;
    onClose: () => void;
    projectID: string;
    sessionHash: string;
    dirPath: string;
    onDownload: () => void;
    onReload: () => void;
}

export default function FilePreview({
    entry,
    canToggleEdit,
    previewKind,
    editMode,
    setEditMode,
    onClose,
    projectID,
    sessionHash,
    dirPath,
    onDownload,
    onReload,
}: Props) {
    const t = useT();
    return (
        <div
            className="flex h-full w-full flex-col overflow-hidden rounded-md border"
            data-testid="preview-pane"
        >
            <div className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-sm">
                <span className="truncate font-mono">{entry?.name ?? t("files:preview.title")}</span>
                <div className="flex items-center gap-1">
                    {/* Edit/View toggle is only shown for markdown — text has no rendered view. */}
                    {canToggleEdit && previewKind === "markdown" && (
                        <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            aria-label={editMode ? t("files:preview.rendered") : t("files:preview.source")}
                            title={editMode ? t("files:preview.rendered") : t("files:preview.source")}
                            aria-pressed={editMode}
                            onClick={() => setEditMode((v) => !v)}
                        >
                            {editMode ? (
                                <Eye className="size-3.5" />
                            ) : (
                                <Pencil className="size-3.5" />
                            )}
                        </Button>
                    )}
                    <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        aria-label={t("files:preview.close")}
                        onClick={onClose}
                    >
                        <X className="size-3.5" />
                    </Button>
                </div>
            </div>
            <div className="flex-1 overflow-hidden">
                {entry ? (
                    <Suspense
                        fallback={
                            <StateView state="loading" what={t("files:preview.viewer")} />
                        }
                    >
                        <Viewer
                            entry={entry}
                            projectID={projectID}
                            sessionHash={sessionHash}
                            dirPath={dirPath}
                            editMode={editMode}
                            onDownload={onDownload}
                            onReload={onReload}
                        />
                    </Suspense>
                ) : (
                    <div className="flex h-full items-center justify-center px-4 text-center text-sm text-muted-foreground">
                        {t("files:preview.selectOne")}
                    </div>
                )}
            </div>
        </div>
    );
}

function Viewer({
    entry,
    projectID,
    sessionHash,
    dirPath,
    editMode,
    onDownload,
    onReload,
}: {
    entry: FileEntryDTO;
    projectID: string;
    sessionHash: string;
    dirPath: string;
    editMode: boolean;
    onDownload: () => void;
    onReload: () => void;
}) {
    const fullPath = joinPath(dirPath, entry.name);
    const kind = pickViewerKind(entry.mime, entry.name);
    if (kind === "image") {
        return (
            <ImageViewer
                projectID={projectID}
                sessionHash={sessionHash}
                path={fullPath}
                size={entry.size}
                mime={entry.mime}
            />
        );
    }
    if (kind === "pdf") {
        return (
            <PdfViewer
                projectID={projectID}
                sessionHash={sessionHash}
                path={fullPath}
            />
        );
    }
    if (kind === "video" || kind === "audio") {
        return (
            <MediaViewer
                projectID={projectID}
                sessionHash={sessionHash}
                path={fullPath}
                size={entry.size}
                kind={kind}
                mime={entry.mime}
            />
        );
    }
    if (kind === "markdown" && entry.size <= SMALL_FILE_LIMIT && !editMode) {
        return (
            <MarkdownViewer
                projectID={projectID}
                sessionHash={sessionHash}
                path={fullPath}
                size={entry.size}
            />
        );
    }
    if (entry.size > SMALL_FILE_LIMIT) {
        return (
            <FileViewerPaged
                projectID={projectID}
                sessionHash={sessionHash}
                path={fullPath}
                size={entry.size}
                onDownload={onDownload}
            />
        );
    }
    return (
        <FileEditor
            key={fullPath}
            projectID={projectID}
            sessionHash={sessionHash}
            path={fullPath}
            onSaved={onReload}
        />
    );
}

export { SMALL_FILE_LIMIT };
