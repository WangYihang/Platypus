import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { DndContext } from "@dnd-kit/core";
import type { SortingState } from "@tanstack/react-table";
import { PanelRightOpen } from "lucide-react";
import { toast } from "sonner";

import { humanizeError } from "../../../lib/humanizeError";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/cn";
import { useDragSensors } from "../../../lib/dnd";
import { useOnValueChange } from "../../../lib/useOnValueChange";
import FileContextMenu from "./FileContextMenu";

import {
    Chmod,
    DeleteFile,
    DownloadArchive,
    DownloadFile,
    Mkdir,
    PickFileToUpload,
    PickSaveLocation,
    RenameFile,
    StatFile,
    UploadFile,
    WriteFile,
} from "@/platform/App.web";
import type { FileEntryDTO } from "@/platform/App.web";
import { basename } from "../../../lib/format";

import FileTable from "./FileTable";
import FileGrid from "./FileGrid";
import Split from "@/components/ui/Split";
import { useViewMode } from "./useViewMode";
import { useListingView, visiblePageEntries } from "./useListingView";
import { listingStatusText, needsIncompleteNotice } from "./listingStatus";
import { allowedChanges, menuTargetsOf, rightsAt, targetMenuProps } from "./listingMenu";
import { entryNameAt } from "./useRowDropTarget";
import FilePagination from "./FilePagination";
import { usePreference } from "../../../lib/preferences";
import { listTransfers } from "../../../lib/transfers";
import { trashRootFor, trashTargetPath } from "./trash";
import {
    ArchiveFormat,
    archiveExtension,
    suggestedArchiveFilename,
} from "./archive";
import FolderArchiveDialog from "./FolderArchiveDialog";
import { type QuickPath, rootOf } from "./quickPaths";
import type { Host } from "../../../lib/api";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useTransfersDrawer } from "../../../components/TransfersDrawer";
import {
    ChmodDialog,
    DeleteConfirmDialog,
    NewFileDialog,
    NewFolderDialog,
    RenameDialog,
} from "./dialogs";
import DriveList from "./DriveList";
import { DRIVES, isAbsolute, isRoot, joinPath, parentPath, splitCrumbs } from "./paths";
import { type FileRights, skipShortcut } from "./keymap";
import { useAskedFile } from "./useAskedFile";
import { useDensity } from "./useDensity";
import { useDirectory } from "./useDirectory";
import { useDragDrop } from "./useDragDrop";
import { usePreviewPane } from "./usePreviewPane";

import FilePreview, { SMALL_FILE_LIMIT } from "./FilePreview";
import FilesChrome, { type FilesChromeHandle } from "./FilesChrome";
import EmptyDirectoryState from "./EmptyDirectoryState";
import IncompleteListingNotice from "./IncompleteListingNotice";
import { pickViewerKind } from "./viewerKind";
import { copyText } from "@/lib/clipboard";
import StateView from "@/components/StateView";
import { useT } from "@/i18n";

interface Props extends FileRights {
    projectID: string;
    sessionHash: string;
    host?: Host | null;
    // Opens a terminal in the directory; absent when the caller cannot.
    onOpenTerminal?: (dir: string) => void;
    // A file to show at the start, by its path.
    file?: string;
    // Whether it is the open view; another one does not ask the host.
    active: boolean;
}

/** What is missing in the archive of a finished transfer, "" for nothing.
 *  The server knows it only at the end, too late for the response. Undefined
 *  when it cannot be asked. */
async function missingIn(projectID: string, transferID: string): Promise<string | undefined> {
    const page = await listTransfers(projectID, { direction: "download" }).catch(() => null);
    const transfer = page?.items.find((t) => t.id === transferID);
    return transfer && (transfer.error_message ?? "");
}

// DirectoryError offers the ways out of a directory that does not open.
function DirectoryError({ dir, root }: { dir: ReturnType<typeof useDirectory>; root: QuickPath }) {
    const t = useT();
    return (
        <div className="flex h-full flex-col items-center justify-center">
            <StateView state="error" what={t("files:thisDirectory")} error={dir.error} onRetry={dir.reload} />
            <div className="flex gap-2">
                {dir.canBack && (
                    <Button
                        size="sm"
                        variant="ghost"
                        onClick={dir.back}
                    >
                        {t("common:actions.back")}
                    </Button>
                )}
                <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => dir.cd(root.path)}
                >
                    {t("files:goToRoot", { root: root.label })}
                </Button>
            </div>
        </div>
    );
}

export default function FileBrowser({
    projectID,
    sessionHash,
    host = null,
    onOpenTerminal,
    file,
    active,
    ...rights
}: Props) {
    const t = useT();
    const { setOpen: setTransfersDrawerOpen } = useTransfersDrawer();
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [sorting, setSorting] = useState<SortingState>([{ id: "name", desc: false }]);
    const preview = usePreviewPane();
    const [showNewFolder, setShowNewFolder] = useState(false);
    const [showNewFile, setShowNewFile] = useState(false);
    const [showRename, setShowRename] = useState(false);
    const [showChmod, setShowChmod] = useState(false);
    const [showDelete, setShowDelete] = useState(false);
    const [showArchive, setShowArchive] = useState(false);
    const [viewMode, setViewMode] = useViewMode();
    const [density, setDensity] = useDensity();
    const asked = useAskedFile(file, preview.setOpen);
    const [hiddenPref, setShowHidden] = usePreference("ui.files.showHidden");
    const [foldersFirst, setFoldersFirst] = usePreference("ui.files.foldersFirst");
    const [useTrash, setUseTrash] = usePreference("ui.files.useTrash");
    const [editMode, setEditMode] = useState(false);
    // Filter narrows the listing to entries whose name contains the
    // operator's query (case-insensitive substring) — driven by Cmd+F
    // in the toolbar. With browse snapshots (#414) the search, like
    // the sort and the hidden-file setting, runs on the agent over the
    // whole directory, debounced; otherwise it narrows the page.
    const [filter, setFilter] = useState(asked.name);
    const showHidden = asked.showHidden(hiddenPref, filter);
    const view = useListingView(sorting, foldersFirst, showHidden, filter);
    const root = rootOf(host);
    const dir = useDirectory(projectID, sessionHash, view, asked.dir, active, root.path);
    const { canWrite, canDelete } = rightsAt(dir.path, rights);
    // Increment-on-trigger signals that pop the path input or focus
    // the filter box. Using a counter rather than a boolean lets the
    // chrome subscribe via `useEffect([signal])` and re-trigger every
    // press, even if the chrome was already in the open state when
    // the previous press fired.
    // Actions the chrome exposes, invoked by the shortcuts below.
    // These were two counters this component incremented for the
    // chrome to watch; see FilesChromeHandle for why that was worse.
    const chromeRef = useRef<FilesChromeHandle>(null);

    // The page as shown: sorted, searched and with dot-files hidden by
    // the agent, or — on agents without browse snapshots — here, over
    // the page. Both views (FileTable / FileGrid) render this order.
    const visibleEntries = useMemo(
        () => visiblePageEntries(dir.paging.mode, dir.entries, sorting, { foldersFirst, showHidden, filter }),
        [dir.paging.mode, dir.entries, sorting, foldersFirst, showHidden, filter],
    );
    const filterTrimmed = filter.trim();

    // Selection covers the entries on screen: a page change, a search
    // or a refresh that takes a row away also takes it out of the
    // selection, so an action never hits a row the operator can't see.
    useOnValueChange(visibleEntries, (next) => {
        const live = new Set(next.map((e) => e.name));
        const found = asked.take(live);
        if (found) {
            setSelected(new Set([found]));
            return;
        }
        setSelected((prev) => {
            const kept = new Set<string>();
            prev.forEach((n) => {
                if (live.has(n)) kept.add(n);
            });
            return kept.size === prev.size ? prev : kept;
        });
    });

    const sensors = useDragSensors(5);

    // Reset selection on cd; preview-open / width state intentionally persists.
    useOnValueChange(dir.path, () => setSelected(new Set()));

    const selectedEntries = useMemo(
        () => visibleEntries.filter((e) => selected.has(e.name)),
        [visibleEntries, selected],
    );

    const previewEntry = useMemo<FileEntryDTO | null>(() => {
        if (!preview.open) return null;
        if (selectedEntries.length !== 1) return null;
        const e = selectedEntries[0];
        // Reading a link reads the file it points to.
        if (e.isDir) return null;
        return e;
    }, [preview.open, selectedEntries]);

    // Reset editMode whenever the previewed entry changes.
    useOnValueChange(previewEntry?.name, () => setEditMode(false));

    const isEditableEntry = useCallback((entry: FileEntryDTO): boolean => {
        if (!canWrite || entry.isDir || entry.isSymlink) return false;
        if (entry.size > SMALL_FILE_LIMIT) return false;
        const k = pickViewerKind(entry.mime, entry.name);
        return k === "text" || k === "markdown";
    }, [canWrite]);

    const previewKind = useMemo(() => {
        if (!previewEntry) return null;
        return pickViewerKind(previewEntry.mime, previewEntry.name);
    }, [previewEntry]);
    const canToggleEdit = !!previewEntry && isEditableEntry(previewEntry);

    // Right-click on a row reconciles selection (right-click on an unselected row
    // first selects it; right-click within an existing multi-selection keeps the set).
    // Stable identity: this is a dependency of the row context menu
    // and of the keydown effect further down, and both now get a
    // memoised `dir` and `preview` to hang off.
    const openEntry = useCallback(
        async (entry: FileEntryDTO) => {
            const path = joinPath(dir.path, entry.name);
            let isDir = entry.isDir;
            if (entry.isSymlink) {
                try {
                    // stat follows the link.
                    isDir = (await StatFile(projectID, sessionHash, path)).isDir;
                } catch (err) {
                    toast.error(`${entry.name} → ${entry.symlinkTarget || "?"}: ${humanizeError(err)}`);
                    return;
                }
            }
            if (isDir) {
                dir.cd(path);
                return;
            }
            setSelected(new Set([entry.name]));
            preview.setOpen(true);
        },
        [dir, preview, projectID, sessionHash, setSelected],
    );

    // One context menu for the whole listing (#414). A right-click is
    // resolved to the row or tile under the pointer through its
    // data-entry-name attribute; anywhere else opens the empty-area
    // menu. Right-clicking an unselected row first selects it;
    // right-clicking within a multi-selection keeps the set.
    const [menuEntry, setMenuEntry] = useState<FileEntryDTO | null>(null);
    const entryAt = (target: EventTarget) => {
        const name = entryNameAt(target);
        return visibleEntries.find((e) => e.name === name) ?? null;
    };
    function onListingContextMenu(ev: React.MouseEvent) {
        const entry = entryAt(ev.target);
        setMenuEntry(entry);
        if (entry && !selected.has(entry.name)) setSelected(new Set([entry.name]));
    }
    // A long press opens the menu too, in Safari without a contextmenu event.
    function onListingTouch(ev: React.PointerEvent) {
        if (ev.pointerType === "touch") setMenuEntry(entryAt(ev.target));
    }
    const menuTargets = menuTargetsOf(menuEntry, selected, selectedEntries);


    function editEntry(entry: FileEntryDTO) {
        setSelected(new Set([entry.name]));
        preview.setOpen(true);
        setEditMode(true);
    }

    const { dragOver, dropHandlers } = useDragDrop({
        projectID,
        sessionHash,
        currentPath: dir.path,
        enabled: canWrite,
        onStart: () => setTransfersDrawerOpen(true),
        onFinished: () => {
            dir.reload();
            toast.success(t("files:done.uploads"));
        },
        onError: (e) => toast.error(e),
        onProgress: (p) => {
            if (p.filename && p.total > 1) {
                toast.message(t("files:uploading", { name: p.filename, n: p.done + 1, total: p.total }));
            }
        },
    });

    const goUp = useCallback(() => {
        if (isRoot(dir.path)) return;
        dir.cd(parentPath(dir.path));
    }, [dir]);

    async function handleUploadClick() {
        const src = await PickFileToUpload(t("files:pick.upload"));
        if (!src) return;
        const name = basename(src);
        setTransfersDrawerOpen(true);
        try {
            if ((await UploadFile(projectID, sessionHash, joinPath(dir.path, name), src)) === false) return;
            toast.success(t("files:done.uploaded", { name }));
            dir.reload();
        } catch (err) {
            toast.error(t("files:failed.upload", { error: humanizeError(err) }));
        }
    }

    async function handleDownloadClick() {
        if (selectedEntries.length === 0) {
            toast.error(t("files:selectFirst"));
            return;
        }
        if (selectedEntries.length === 1 && !selectedEntries[0].isDir) {
            const entry = selectedEntries[0];
            const dst = await PickSaveLocation(t("files:pick.save"), entry.name);
            if (!dst) return;
            setTransfersDrawerOpen(true);
            try {
                await DownloadFile(projectID, sessionHash, joinPath(dir.path, entry.name), dst);
                toast.success(t("files:done.downloaded", { name: entry.name }));
            } catch (err) {
                toast.error(t("files:failed.download", { error: humanizeError(err) }));
            }
            return;
        }
        // Folders / multi-selections package as a single archive built server-side
        // in chunks; the dialog confirms the format.
        setShowArchive(true);
    }

    async function handleArchiveConfirm(format: ArchiveFormat) {
        const names = selectedEntries.map((e) => e.name);
        const single = names.length === 1 ? names[0] : names;
        const filename = suggestedArchiveFilename(single, format);
        const dst = await PickSaveLocation(t("files:pick.archive"), filename);
        if (!dst) {
            setShowArchive(false);
            return;
        }
        setShowArchive(false);
        setTransfersDrawerOpen(true);
        try {
            const remotePaths = selectedEntries.map((e) => joinPath(dir.path, e.name));
            const id = await DownloadArchive(projectID, sessionHash, remotePaths, dst, format);
            const missing = await missingIn(projectID, id);
            if (missing === undefined) {
                toast.warning(t("files:archive.unsure", { name: filename }));
                return;
            }
            if (missing) {
                toast.warning(t("files:archive.incomplete", { name: filename }), {
                    description: t("files:archive.missing", { missing }),
                    duration: Infinity,
                    closeButton: true,
                    action: { label: t("files:archive.showTransfer"), onClick: () => setTransfersDrawerOpen(true) },
                });
                return;
            }
            toast.success(
                t("files:done.archived", { count: names.length, format: archiveExtension(format).slice(1) }),
            );
        } catch (err) {
            toast.error(t("files:failed.archive", { error: humanizeError(err) }));
        }
    }

    async function handleCreateFolder(name: string) {
        try {
            await Mkdir(projectID, sessionHash, joinPath(dir.path, name), false, 0o755);
            toast.success(t("files:done.created", { name }));
            dir.reload();
        } catch (err) {
            toast.error(t("files:failed.mkdir", { error: humanizeError(err) }));
        }
    }

    async function handleCreateFile(name: string) {
        if (name.includes("/") || name.includes("\\")) {
            toast.error(t("files:badName"));
            return;
        }
        try {
            await WriteFile(projectID, sessionHash, joinPath(dir.path, name), new Uint8Array());
            toast.success(t("files:done.created", { name }));
            dir.reload();
        } catch (err) {
            toast.error(t("files:failed.newFile", { error: humanizeError(err) }));
        }
    }

    async function handleRename(newName: string) {
        const entry = selectedEntries[0];
        if (!entry) return;
        try {
            await RenameFile(
                projectID,
                sessionHash,
                joinPath(dir.path, entry.name),
                joinPath(dir.path, newName),
            );
            toast.success(t("files:done.renamed", { name: newName }));
            dir.reload();
        } catch (err) {
            toast.error(t("files:failed.rename", { error: humanizeError(err) }));
        }
    }

    async function handleChmod(mode: number) {
        const entry = selectedEntries[0];
        if (!entry) return;
        try {
            await Chmod(projectID, sessionHash, joinPath(dir.path, entry.name), mode);
            // i18n-ignore: a command
            toast.success(`chmod ${mode.toString(8)} ${entry.name}`);
            dir.reload();
        } catch (err) {
            toast.error(t("files:failed.chmod", { error: humanizeError(err) }));
        }
    }

    async function handleDelete() {
        const total = selectedEntries.length;
        if (total === 0) return;
        const running = (n: number) => t(useTrash ? "files:trashing" : "files:deleting", { n, total });
        // Single-id sonner toast that updates per item — gives the
        // operator a live "n of N" instead of a silent UI when the
        // batch takes a few seconds.
        const toastId = `files-delete-${Date.now()}`;
        if (total > 1) {
            toast.loading(running(1), { id: toastId });
        }
        if (useTrash) {
            // Best-effort mkdir of the trash root — ignore EEXIST and
            // similar failures here; the rename below will surface
            // any real problem (permissions, cross-device, …).
            try {
                await Mkdir(projectID, sessionHash, trashRootFor(dir.path), true, 0o700);
            } catch {
                // Swallow. If the rename can't proceed we'll catch it
                // on the next call and show a useful error.
            }
        }
        let processed = 0;
        for (const entry of selectedEntries) {
            try {
                if (useTrash) {
                    await RenameFile(
                        projectID,
                        sessionHash,
                        joinPath(dir.path, entry.name),
                        trashTargetPath(dir.path, entry.name),
                    );
                } else {
                    await DeleteFile(
                        projectID,
                        sessionHash,
                        joinPath(dir.path, entry.name),
                        entry.isDir,
                    );
                }
            } catch (err) {
                toast.error(
                    t(useTrash ? "files:failed.trash" : "files:failed.delete", { name: entry.name, error: humanizeError(err) }),
                    { id: total > 1 ? toastId : undefined },
                );
                dir.reload();
                return;
            }
            processed += 1;
            if (total > 1 && processed < total) {
                toast.loading(running(processed + 1), { id: toastId });
            }
        }
        toast.success(t(useTrash ? "files:done.trashed" : "files:done.deleted", { count: total }), {
            id: total > 1 ? toastId : undefined,
        });
        dir.reload();
    }

    function handleOpenInTerminal(entry?: FileEntryDTO) {
        // Resolve the cd target: a directory entry → that dir; a file
        // entry → its parent (we already cd'd into it to view); no
        // entry → the current path.
        const targetDir = entry && entry.isDir
            ? joinPath(dir.path, entry.name)
            : dir.path;
        onOpenTerminal?.(targetDir);
    }

    function handleInternalMove(from: FileEntryDTO, toDirName: string) {
        const sourcePath = joinPath(dir.path, from.name);
        const sibling = visibleEntries.find((e) => e.name === toDirName && e.isDir);
        const destDir = sibling
            ? joinPath(dir.path, toDirName)
            : isAbsolute(toDirName)
              ? toDirName
              : joinPath(dir.path, toDirName);
        const destPath = joinPath(destDir, from.name);
        if (sourcePath === destPath) return;
        void (async () => {
            try {
                await RenameFile(projectID, sessionHash, sourcePath, destPath);
                toast.success(t("files:done.moved", { name: from.name, to: destDir }));
                dir.reload();
            } catch (err) {
                toast.error(t("files:failed.move", { error: humanizeError(err) }));
            }
        })();
    }

    // Container-level keyboard shortcuts. Skip when CodeMirror is mounted (Backspace
    // there must edit text, not pop the directory) or when typing in any input.
    // Binds one window keydown listener, depending on the full set the
    // handler closes over. That list used to name hand-picked fields
    // (dir.path, dir.canBack, preview.open, a join() of the selected
    // names) under a suppression comment, so the handler could hold a
    // `dir` or `preview` from an earlier render whenever something
    // changed that wasn't on it — a shortcut acting on a stale
    // directory. useDirectory and usePreviewPane memoise what they
    // return now, so naming the objects is both correct and cheap.
    useEffect(() => {
        function onKey(ev: KeyboardEvent) {
            if (skipShortcut(ev, preview.open, { canWrite, canDelete })) return;
            if (ev.key === "Backspace") {
                ev.preventDefault();
                goUp();
            } else if (ev.key === "F2" && selectedEntries.length === 1) {
                ev.preventDefault();
                setShowRename(true);
            } else if (ev.key === "Delete" && selectedEntries.length > 0) {
                ev.preventDefault();
                setShowDelete(true);
            } else if ((ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === "n") {
                ev.preventDefault();
                setShowNewFolder(true);
            } else if (ev.key === " " && selectedEntries.length === 1) {
                // Quick-Look style toggle: Space opens/closes the preview pane.
                ev.preventDefault();
                preview.toggle();
            } else if (ev.key === "Escape" && preview.open) {
                ev.preventDefault();
                preview.close();
            } else if (ev.key === "Enter" && selectedEntries.length === 1) {
                ev.preventDefault();
                void openEntry(selectedEntries[0]);
            } else if ((ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === "l") {
                // Cmd/Ctrl-L mirrors the browser's "focus location
                // bar" — opens the path-input mode in the chrome.
                ev.preventDefault();
                chromeRef.current?.openPathInput();
            } else if ((ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === "f") {
                ev.preventDefault();
                chromeRef.current?.focusFilter();
            } else if (ev.altKey && ev.key === "ArrowLeft") {
                ev.preventDefault();
                if (dir.canBack) dir.back();
            } else if (ev.altKey && ev.key === "ArrowRight") {
                ev.preventDefault();
                if (dir.canForward) dir.forward();
            } else if (ev.key === "F5") {
                ev.preventDefault();
                dir.reload();
            }
        }
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, [goUp, dir, preview, openEntry, selectedEntries, canWrite, canDelete]);

    const crumbs = splitCrumbs(dir.path, t("files:drives.title"));
    const statusText = listingStatusText({
        shown: visibleEntries.length,
        paging: dir.paging,
        pageEntries: dir.entries,
        showHidden,
        filtering: !!filterTrimmed,
        selected: selectedEntries,
    });
    const previewExpanded = preview.open && !!previewEntry;

    const change = allowedChanges(
        dir.path,
        { canWrite, canDelete },
        {
            rename: () => setShowRename(true),
            chmod: () => setShowChmod(true),
            move: handleInternalMove,
            create: {
                onNewFile: () => setShowNewFile(true),
                onNewFolder: () => setShowNewFolder(true),
                onUploadHere: () => void handleUploadClick(),
            },
            remove: () => setShowDelete(true),
        },
    );

    const listing = (
        <FileContextMenu
            {...targetMenuProps(menuEntry, menuTargets, {
                open: (e) => void openEntry(e),
                edit: editEntry,
                isEditable: isEditableEntry,
                rename: change.rename,
                chmod: change.chmod,
                copyPath: (e) => void copyText(joinPath(dir.path, e.name), t("files:done.copiedPath")),
                copyName: (e) => void copyText(e.name, t("files:done.copiedName")),
                openInTerminal: onOpenTerminal ? handleOpenInTerminal : undefined,
            })}
            onDownload={handleDownloadClick}
            onDelete={change.remove}
            {...change.create}
        >
            <div
                className={cn(
                    "h-full w-full overflow-auto rounded-md border",
                    dragOver && "bg-accent/40 outline outline-2 outline-primary",
                )}
                onContextMenu={onListingContextMenu}
                onPointerDown={onListingTouch}
                {...dropHandlers}
            >
                {dir.error ? (
                    <DirectoryError dir={dir} root={root} />
                ) : visibleEntries.length === 0 && !dir.loading ? (
                    <EmptyDirectoryState
                        hasFilter={!!filterTrimmed}
                        onClearFilter={() => setFilter("")}
                        create={change.create}
                    />
                ) : viewMode === "grid" ? (
                    <FileGrid
                        entries={visibleEntries}
                        currentPath={dir.path}
                        selectedNames={selected}
                        setSelectedNames={setSelected}
                        onOpen={openEntry}
                        onInternalMove={change.move}
                        projectID={projectID}
                        sessionHash={sessionHash}
                    />
                ) : (
                    <FileTable
                        entries={visibleEntries}
                        currentPath={dir.path}
                        selectedNames={selected}
                        setSelectedNames={setSelected}
                        onOpen={openEntry}
                        sorting={sorting}
                        setSorting={setSorting}
                        onInternalMove={change.move}
                        density={density}
                    />
                )}
            </div>
        </FileContextMenu>
    );

    return (
        <DndContext sensors={sensors}>
            <div className="flex h-full min-h-0 flex-col gap-1.5">
                <FilesChrome
                    crumbs={crumbs}
                    currentPath={dir.path}
                    host={host}
                    canGoUp={!isRoot(dir.path)}
                    onGoUp={goUp}
                    canBack={dir.canBack}
                    canForward={dir.canForward}
                    onBack={dir.back}
                    onForward={dir.forward}
                    onCd={dir.cd}
                    statusText={statusText}
                    viewMode={viewMode}
                    setViewMode={setViewMode}
                    density={density}
                    setDensity={setDensity}
                    showHidden={showHidden}
                    setShowHidden={setShowHidden}
                    foldersFirst={foldersFirst}
                    setFoldersFirst={setFoldersFirst}
                    useTrash={useTrash}
                    setUseTrash={setUseTrash}
                    sorting={sorting}
                    setSorting={setSorting}
                    filter={filter}
                    setFilter={setFilter}
                    handleRef={chromeRef}
                />

                {!dir.error && needsIncompleteNotice(dir.paging) && (
                    <IncompleteListingNotice loaded={dir.entries.length} hasMore={dir.paging.hasMore} />
                )}

                {/* The listing stays put in the tree whether or not the
                    preview is showing: selecting a file (a right-click
                    does) can open the preview, and a remount would
                    close the listing's context menu. */}
                {dir.path === DRIVES ? (
                    <DriveList onOpen={dir.cd} />
                ) : (
                    <>
                        <div className="flex min-h-0 flex-1 gap-1">
                            <Split
                                direction="row"
                                storageKey="files-preview-split"
                                defaultPercent={62}
                                minPercent={30}
                                maxPercent={80}
                                className="flex-1"
                                collapsed={!previewExpanded}
                            >
                                {listing}
                                {previewExpanded && (
                                    <FilePreview
                                        entry={previewEntry}
                                        canToggleEdit={canToggleEdit}
                                        previewKind={previewKind}
                                        editMode={editMode}
                                        setEditMode={setEditMode}
                                        onClose={preview.close}
                                        projectID={projectID}
                                        sessionHash={sessionHash}
                                        dirPath={dir.path}
                                        onDownload={handleDownloadClick}
                                        onReload={dir.reload}
                                    />
                                )}
                            </Split>
                            {!previewExpanded && (
                                <Tooltip>
                                    <TooltipTrigger asChild>
                                        <Button
                                            type="button"
                                            aria-label={t("files:preview.open")}
                                            data-testid="files-preview-rail"
                                            onClick={() => preview.setOpen(true)}
                                            size="icon-xs"
                                            variant="outline"
                                            className="h-full shrink-0"
                                        >
                                            <PanelRightOpen className="size-3.5" />
                                        </Button>
                                    </TooltipTrigger>
                                    <TooltipContent side="left">{t("files:preview.title")}</TooltipContent>
                                </Tooltip>
                            )}
                        </div>
                        {!dir.error && <FilePagination paging={dir.paging} />}
                    </>
                )}
            </div>

            <FolderArchiveDialog
                open={showArchive}
                onOpenChange={setShowArchive}
                names={selectedEntries.map((e) => e.name)}
                onConfirm={handleArchiveConfirm}
            />
            <NewFileDialog
                open={showNewFile}
                onOpenChange={setShowNewFile}
                parentPath={dir.path}
                onConfirm={handleCreateFile}
            />
            <NewFolderDialog
                open={showNewFolder}
                onOpenChange={setShowNewFolder}
                parentPath={dir.path}
                onConfirm={handleCreateFolder}
            />
            <RenameDialog
                open={showRename}
                onOpenChange={setShowRename}
                entry={selectedEntries[0] ?? null}
                onConfirm={handleRename}
            />
            <ChmodDialog
                open={showChmod}
                onOpenChange={setShowChmod}
                entry={selectedEntries[0] ?? null}
                onConfirm={handleChmod}
            />
            <DeleteConfirmDialog
                open={showDelete}
                onOpenChange={setShowDelete}
                entries={selectedEntries}
                onConfirm={handleDelete}
            />
        </DndContext>
    );
}
