import { Suspense, useState } from "react";
import { ArrowLeft, Eye, Pencil, X } from "lucide-react";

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
    onDirty: (dirty: boolean) => void;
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
    onDirty,
}: Props) {
    const t = useT();
    const [bar, setBar] = useState<HTMLElement | null>(null);
    return (
        <div
            // On a phone it covers the screen.
            className="flex h-full w-full flex-col overflow-hidden rounded-md border max-md:fixed max-md:inset-0 max-md:z-40 max-md:rounded-none max-md:border-0 max-md:bg-background"
            data-testid="preview-pane"
        >
            <div className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-sm">
                <div className="flex min-w-0 items-center gap-1">
                    <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        className="-ml-2 shrink-0 md:hidden"
                        aria-label={t("files:preview.back")}
                        onClick={onClose}
                    >
                        <ArrowLeft />
                    </Button>
                    <FileName name={entry?.name ?? t("files:preview.title")} title={entry && joinPath(dirPath, entry.name)} />
                </div>
                <div className="flex shrink-0 items-center gap-1">
                    <div ref={setBar} className="flex items-center gap-2" />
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
                        className="max-md:hidden"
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
                            onDirty={onDirty}
                            bar={bar}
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

/** So many letters at the end of a name stay. */
const ENDING = 10;

// FileName cuts a long name before its ending, which says what kind of file it is.
function FileName({ name, title }: { name: string; title?: string | null }) {
    const letters = Array.from(name);
    return (
        <span className="flex min-w-0 font-mono whitespace-pre" title={title ?? undefined}>
            <span className="truncate">{letters.slice(0, -ENDING).join("")}</span>
            <span className={letters.length > ENDING ? "shrink-0" : "truncate"}>{letters.slice(-ENDING).join("")}</span>
        </span>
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
    onDirty,
    bar,
}: {
    entry: FileEntryDTO;
    projectID: string;
    sessionHash: string;
    dirPath: string;
    editMode: boolean;
    onDownload: () => void;
    onReload: () => void;
    onDirty: (dirty: boolean) => void;
    bar: HTMLElement | null;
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
            onDirty={onDirty}
            bar={bar}
        />
    );
}

export { SMALL_FILE_LIMIT };
