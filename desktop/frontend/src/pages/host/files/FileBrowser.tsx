import { type ComponentProps, type SyntheticEvent, useCallback, useMemo, useRef, useState } from "react";
import { DndContext } from "@dnd-kit/core";
import type { SortingState } from "@tanstack/react-table";
import { PanelRightOpen } from "lucide-react";
import { toast } from "sonner";

import { humanizeError } from "../../../lib/humanizeError";
import { Button } from "@/components/ui/button";
import { useDragSensors } from "../../../lib/dnd";
import { only } from "../../../lib/list";
import { useOnValueChange } from "../../../lib/useOnValueChange";
import FileContextMenu from "./FileContextMenu";

import {
    Chmod,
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
import { allowedChanges, type FileRights, menuTargetsOf, rightsAt, targetMenuProps } from "./listingMenu";
import { ENTRY_NAME_ATTR, entryNameAt } from "./useRowDropTarget";
import FilePagination from "./FilePagination";
import { usePreference } from "../../../lib/preferences";
import { listTransfers } from "../../../lib/transfers";
import { trashRootFor, trashTargetPath } from "./trash";
import type { ArchiveFormat } from "./archive";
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
import DirectoryDrop from "./DirectoryDrop";
import DriveList from "./DriveList";
import { DRIVES, isAbsolute, isRoot, joinPath, parentPath, splitCrumbs } from "./paths";
import { useFileShortcuts } from "./useFileShortcuts";
import { useNextRow } from "./useNextRow";
import { useAskedFile } from "./useAskedFile";
import { useDensity } from "./useDensity";
import { useDirectory } from "./useDirectory";
import { usePreviewPane } from "./usePreviewPane";

import FilePreview, { SMALL_FILE_LIMIT } from "./FilePreview";
import FilesChrome, { type FilesChromeHandle } from "./FilesChrome";
import EmptyDirectoryState from "./EmptyDirectoryState";
import IncompleteListingNotice from "./IncompleteListingNotice";
import { pickViewerKind } from "./viewerKind";
import { copyText } from "@/lib/clipboard";
import { hasControlChar } from "@/lib/shellWord";
import StateView from "@/components/StateView";
import { useUnsaved } from "@/components/unsaved";
import { useIsPhone } from "@/lib/useMediaQuery";
import { lazyDialog } from "@/components/lazyPart";
import { useT, withTexts } from "@/i18n";
import { focusOr } from "@/lib/returnFocus";
import { searchToRows } from "@/components/useRowKeys";

const FolderArchiveDialog = lazyDialog(withTexts(() => import("./FolderArchiveDialog"), "files"));
const loadRemoveEntries = withTexts(() => import("./removeEntries"), "files", "transfers");
const ArchiveDialog = ({ open, ...props }: ComponentProps<typeof FolderArchiveDialog> & { open: boolean }) => open && <FolderArchiveDialog {...props} />;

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

const previewed = (open: boolean, entry: FileEntryDTO | undefined) => (open && entry && !entry.isDir ? entry : null);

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
    const listed = useDirectory(projectID, sessionHash, view, asked.dir, active, root.path);

    // While a file has changes, the editor stays on it, whatever is selected.
    const [dirty, setDirty] = useState(false);
    const phone = useIsPhone();
    // On a phone a file covers the list, so only opening one shows it.
    const [opened, setOpened] = useState("");
    const [shown, setShown] = useState<FileEntryDTO | null>(null);
    const [edition, setEdition] = useState(0);
    const askFirst = useUnsaved(dirty, { file: shown?.name });
    /** Goes on once the changes are saved or given up. */
    const leaveFile = useCallback(
        (then: () => void) => {
            if (!dirty) return then();
            askFirst(() => {
                setDirty(false);
                setEdition((n) => n + 1); // a new editor, without the changes
                then();
            });
        },
        [dirty, setDirty, askFirst],
    );
    const dir = useMemo(
        () => ({
            ...listed,
            cd: (path: string) => leaveFile(() => listed.cd(path)),
            back: () => leaveFile(listed.back),
            forward: () => leaveFile(listed.forward),
        }),
        [listed, leaveFile],
    );
    const { canWrite, canDelete } = rightsAt(dir.path, rights);
    // What the shortcuts below ask of the chrome, see FilesChromeHandle.
    const chromeRef = useRef<FilesChromeHandle>(null);
    const listingRef = useRef<HTMLDivElement>(null);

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
            setOpened(found);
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

    const nextRow = useNextRow(visibleEntries, dir.path, selected);
    const sensors = useDragSensors(5);

    // Reset selection on cd; preview-open / width state intentionally persists.
    useOnValueChange(dir.path, () => {
        setSelected(new Set());
        setOpened("");
    });

    const selectedEntries = useMemo(
        () => visibleEntries.filter((e) => selected.has(e.name)),
        [visibleEntries, selected],
    );

    const onlySelected = only(selectedEntries);
    // Reading a link reads the file it points to.
    const wanted = phone
        ? previewed(true, visibleEntries.find((e) => e.name === opened))
        : previewed(preview.open, onlySelected);
    const previewEntry = dirty ? shown : wanted;
    if (previewEntry !== shown) setShown(previewEntry);

    // Reset editMode whenever the previewed entry changes.
    useOnValueChange(previewEntry?.name, () => setEditMode(false));

    const isEditableEntry = (entry: FileEntryDTO): boolean => {
        if (!canWrite || entry.isDir || entry.isSymlink) return false;
        if (entry.size > SMALL_FILE_LIMIT) return false;
        const k = pickViewerKind(entry.mime, entry.name);
        return k === "text" || k === "markdown";
    };

    const previewKind = useMemo(() => {
        if (!previewEntry) return null;
        return pickViewerKind(previewEntry.mime, previewEntry.name);
    }, [previewEntry]);
    const canToggleEdit = !!previewEntry && isEditableEntry(previewEntry);

    const setPreviewOpen = preview.setOpen;
    const shownName = shown?.name;
    const show = useCallback(
        (entry: FileEntryDTO) => {
            const open = () => {
                setSelected(new Set([entry.name]));
                setOpened(entry.name);
                setPreviewOpen(true);
            };
            if (entry.name === shownName) open();
            else leaveFile(open);
        },
        [leaveFile, setPreviewOpen, shownName],
    );
    // A click alone shows the file. A tick or a menu leaves the one with changes open.
    const select = useCallback(
        (names: Set<string>, clicked?: FileEntryDTO) => {
            if (clicked && !clicked.isDir && clicked.name !== shownName) leaveFile(() => setSelected(names));
            else setSelected(names);
        },
        [leaveFile, shownName],
    );

    // Right-click on a row reconciles selection (right-click on an unselected row
    // first selects it; right-click within an existing multi-selection keeps the set).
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
            show(entry);
        },
        [dir, show, projectID, sessionHash],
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
    // A long press opens the menu too, in Safari without a contextmenu event:
    // what was pressed is noted first, and selected once the menu opens.
    const pressed = useRef<FileEntryDTO | null>(null);
    function press(ev: SyntheticEvent) {
        pressed.current = entryAt(ev.target);
        setMenuEntry(pressed.current);
    }
    function onMenu(open: boolean) {
        const name = pressed.current?.name;
        if (open && name !== undefined && !selected.has(name)) setSelected(new Set([name]));
    }
    const menuTargets = menuTargetsOf(menuEntry, selected, selectedEntries);


    function editEntry(entry: FileEntryDTO) {
        if (entry.name === shown?.name) return setEditMode(true);
        leaveFile(() => {
            show(entry);
            setEditMode(true);
        });
    }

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
        const entry = only(selectedEntries);
        if (entry && !entry.isDir) {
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

    async function handleArchiveConfirm(format: ArchiveFormat, filename: string) {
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
                t("files:done.archived", { count: selectedEntries.length, format }),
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
            setSelected(new Set([newName]));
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
        const [first] = selectedEntries;
        if (!first) return;
        const { removeEntries } = await loadRemoveEntries();
        await removeEntries({
            projectID,
            agentID: sessionHash,
            paths: selectedEntries.map((e) => joinPath(dir.path, e.name)),
            first,
            trash: useTrash && { root: trashRootFor(dir.path), to: trashTargetPath(dir.path, first.name) },
            onEnd: dir.reload,
        });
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

    // A path is often pasted into a terminal, which takes control characters
    // for keys.
    function copyName(name: string, done: string) {
        if (hasControlChar(name)) toast.warning(t("files:done.notCopied"));
        else void copyText(name, done);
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

    const previewExpanded = !!previewEntry;

    /** The file with changes may be one that is moved or deleted. */
    const leaving = (entries: readonly FileEntryDTO[], then: () => void) =>
        entries.some((e) => e.name === shown?.name) ? leaveFile(then) : then();

    const change = allowedChanges(
        dir.path,
        { canWrite, canDelete },
        {
            rename: () => leaving(selectedEntries, () => setShowRename(true)),
            chmod: () => setShowChmod(true),
            move: (from, to) => leaving([from], () => handleInternalMove(from, to)),
            create: {
                onNewFile: () => setShowNewFile(true),
                onNewFolder: () => setShowNewFolder(true),
                onUploadHere: () => void handleUploadClick(),
            },
            remove: () => leaving(selectedEntries, () => setShowDelete(true)),
        },
    );

    const closePreview = () => leaveFile(() => {
        // What has the keyboard may go with the preview.
        const name = CSS.escape(previewEntry?.name ?? "");
        focusOr(listingRef.current?.querySelector<HTMLElement>(`[${ENTRY_NAME_ATTR}="${name}"]`));
        setOpened("");
        if (!phone) preview.close();
    });
    useFileShortcuts({
        active,
        editing: editMode,
        previewing: previewExpanded,
        dir,
        grid: viewMode === "grid",
        entries: visibleEntries,
        selected: selectedEntries,
        select: setSelected,
        goUp,
        openPathInput: () => chromeRef.current?.openPathInput(),
        openEntry: (entry) => void openEntry(entry),
        togglePreview: (entry) => {
            if (preview.open && entry.name === shown?.name) closePreview();
            else show(entry);
        },
        create: change.create,
        rename: change.rename,
        remove: change.remove,
        closePreview,
    });

    const crumbs = splitCrumbs(dir.path, t("files:drives.title"));
    const statusText = listingStatusText({
        shown: visibleEntries.length,
        paging: dir.paging,
        pageEntries: dir.entries,
        showHidden,
        filtering: !!filterTrimmed,
        selected: selectedEntries,
    });
    const listing = (
        <FileContextMenu
            {...targetMenuProps(menuEntry, menuTargets, {
                open: (e) => void openEntry(e),
                edit: editEntry,
                isEditable: isEditableEntry,
                rename: change.rename,
                chmod: change.chmod,
                copyPath: (e) => copyName(joinPath(dir.path, e.name), t("files:done.copiedPath")),
                copyName: (e) => copyName(e.name, t("files:done.copiedName")),
                openInTerminal: onOpenTerminal ? handleOpenInTerminal : undefined,
            })}
            onOpenChange={onMenu}
            onDownload={handleDownloadClick}
            onDelete={change.remove}
            {...change.create}
        >
            <div
                ref={listingRef}
                className="h-full w-full overflow-auto rounded-md border"
                onContextMenu={press}
                onPointerDown={(ev) => ev.pointerType === "touch" && press(ev)}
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
                        setSelectedNames={select}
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
                        setSelectedNames={select}
                        onOpen={openEntry}
                        sorting={sorting}
                        setSorting={setSorting}
                        onInternalMove={change.move}
                        density={density}
                        nextRow={nextRow}
                    />
                )}
            </div>
        </FileContextMenu>
    );

    return (
        <DndContext sensors={sensors}>
            <div className="flex h-full min-h-0 flex-col gap-1.5" onKeyDown={searchToRows}>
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
                    create={change.create}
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
                                <DirectoryDrop projectID={projectID} agentID={sessionHash} host={host} folder={dir.path} canWrite={canWrite} onUploaded={dir.reload}>
                                    {listing}
                                </DirectoryDrop>
                                {previewExpanded && (
                                    <FilePreview
                                        key={edition}
                                        entry={previewEntry}
                                        canToggleEdit={canToggleEdit}
                                        previewKind={previewKind}
                                        editMode={editMode}
                                        setEditMode={(next) => leaveFile(() => setEditMode(next))}
                                        onClose={closePreview}
                                        projectID={projectID}
                                        sessionHash={sessionHash}
                                        dirPath={dir.path}
                                        onDownload={handleDownloadClick}
                                        onReload={dir.reload}
                                        onDirty={setDirty}
                                    />
                                )}
                            </Split>
                            {!previewExpanded && !phone && (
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

            <ArchiveDialog
                open={showArchive}
                onClose={() => setShowArchive(false)}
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
