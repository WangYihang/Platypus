import { ReactNode } from "react";

import {
    ContextMenu,
    ContextMenuContent,
    ContextMenuItem,
    ContextMenuSeparator,
    ContextMenuShortcut,
    ContextMenuTrigger,
} from "@/components/ui/context-menu";
import type { FileEntryDTO } from "@/platform/App.web";
import { type T, useT } from "@/i18n";

// FileContextMenu is the right-click overlay for the file pane. Two
// variants share the primitive:
//
//   row    — over a file or folder row (or a multi-selection); hosts
//            Open/Preview, Download, Rename, Chmod, Copy path/name,
//            Delete.
//   empty  — over the blank area of the pane; hosts New file, New
//            folder, Upload here, Paste (placeholder), Refresh.
//
// Selection management lives outside this component: the row's
// onContextMenu wiring is responsible for selecting the row before
// opening the menu (matching OS conventions). The component just
// renders whichever entries you hand it.
//
// Items hide when the corresponding callback isn't wired so callers
// can scope which actions are exposed (e.g. a viewer-tier user without
// delete perms simply doesn't pass onDelete).

type Variant = { kind: "row"; entries: FileEntryDTO[] } | { kind: "empty" };

interface Props {
    variant: Variant;
    children: ReactNode;
    // Forwarded to Radix's ContextMenu root so callers can react to
    // open/close — most commonly to fix selection state when a user
    // right-clicks an unselected row (the row should become the
    // selection target before the menu's actions resolve).
    onOpenChange?: (open: boolean) => void;
    // Row callbacks.
    onOpen?: () => void;
    // onEdit is offered alongside onOpen for files that mount the
    // CodeMirror editor — the toolbar used to be the only way operators
    // could find that path, which left "where's the edit button?" as a
    // recurring complaint. Wiring it is the caller's call: pass undefined
    // for kinds that have no editor (images, video, …) and the item just
    // hides.
    onEdit?: () => void;
    onDownload?: () => void;
    onRename?: () => void;
    onChmod?: () => void;
    onCopyPath?: () => void;
    onCopyName?: () => void;
    onDelete?: () => void;
    // Cross-cutting: spawn a shell in the bottom drawer and seed it
    // with `cd <thisDir>`. Wired on the empty-area menu (cd's into
    // the current path) and on rows whose entry is a directory
    // (cd's into that directory).
    onOpenInTerminal?: () => void;
    // Empty-area callbacks.
    onNewFile?: () => void;
    onNewFolder?: () => void;
    onUploadHere?: () => void;
}

export default function FileContextMenu({
    variant,
    children,
    onOpenChange,
    onOpen,
    onEdit,
    onDownload,
    onRename,
    onChmod,
    onCopyPath,
    onCopyName,
    onDelete,
    onOpenInTerminal,
    onNewFile,
    onNewFolder,
    onUploadHere,
}: Props) {
    const t = useT();
    return (
        <ContextMenu onOpenChange={onOpenChange}>
            <ContextMenuTrigger asChild>{children}</ContextMenuTrigger>
            <ContextMenuContent>
                {variant.kind === "row"
                    ? renderRowItems(t, variant.entries, {
                          onOpen,
                          onEdit,
                          onDownload,
                          onRename,
                          onChmod,
                          onCopyPath,
                          onCopyName,
                          onOpenInTerminal,
                          onDelete,
                      })
                    : renderEmptyItems(t, {
                          onNewFile,
                          onNewFolder,
                          onUploadHere,
                          onOpenInTerminal,
                      })}
            </ContextMenuContent>
        </ContextMenu>
    );
}

function renderRowItems(
    t: T,
    entries: FileEntryDTO[],
    cbs: Pick<
        Props,
        | "onOpen"
        | "onEdit"
        | "onDownload"
        | "onRename"
        | "onChmod"
        | "onCopyPath"
        | "onCopyName"
        | "onOpenInTerminal"
        | "onDelete"
    >,
) {
    const single = entries.length === 1 ? entries[0] : null;

    return (
        <>
            {cbs.onOpen && (
                <ContextMenuItem onSelect={cbs.onOpen}>
                    {t("files:menu.open")}
                    {/* i18n-ignore: keys */}
                    <ContextMenuShortcut>Enter</ContextMenuShortcut>
                </ContextMenuItem>
            )}
            {cbs.onEdit && (
                <ContextMenuItem onSelect={cbs.onEdit}>
                    {t("common:actions.edit")}
                </ContextMenuItem>
            )}
            {cbs.onDownload && (
                <ContextMenuItem onSelect={cbs.onDownload}>{t("common:actions.download")}</ContextMenuItem>
            )}
            {single && cbs.onOpenInTerminal && (
                <ContextMenuItem onSelect={cbs.onOpenInTerminal}>
                    {t("files:menu.terminal")}
                </ContextMenuItem>
            )}
            {/* Rename + Chmod only meaningful for a single entry. */}
            {single && cbs.onRename && (
                <ContextMenuItem onSelect={cbs.onRename}>
                    {t("common:actions.rename")}
                    <ContextMenuShortcut>F2</ContextMenuShortcut>
                </ContextMenuItem>
            )}
            {single && cbs.onChmod && (
                <ContextMenuItem onSelect={cbs.onChmod}>{t("files:menu.chmod")}</ContextMenuItem>
            )}
            {(cbs.onCopyPath || cbs.onCopyName) && <ContextMenuSeparator />}
            {cbs.onCopyPath && (
                <ContextMenuItem onSelect={cbs.onCopyPath}>{t("files:menu.copyPath")}</ContextMenuItem>
            )}
            {cbs.onCopyName && (
                <ContextMenuItem onSelect={cbs.onCopyName}>{t("files:menu.copyName")}</ContextMenuItem>
            )}
            {cbs.onDelete && (
                <>
                    <ContextMenuSeparator />
                    <ContextMenuItem variant="destructive" onSelect={cbs.onDelete}>
                        {t("common:actions.delete")}
                        {/* i18n-ignore: keys */}
                        <ContextMenuShortcut>Del</ContextMenuShortcut>
                    </ContextMenuItem>
                </>
            )}
        </>
    );
}

function renderEmptyItems(
    t: T,
    cbs: Pick<
        Props,
        "onNewFile" | "onNewFolder" | "onUploadHere" | "onOpenInTerminal"
    >,
) {
    return (
        <>
            {cbs.onNewFile && (
                <ContextMenuItem onSelect={cbs.onNewFile}>
                    {t("files:actions.newFile")}
                    {/* i18n-ignore: keys */}
                    <ContextMenuShortcut>Ctrl+N</ContextMenuShortcut>
                </ContextMenuItem>
            )}
            {cbs.onNewFolder && (
                <ContextMenuItem onSelect={cbs.onNewFolder}>
                    {t("files:actions.newFolder")}
                    {/* i18n-ignore: keys */}
                    <ContextMenuShortcut>Ctrl+Shift+N</ContextMenuShortcut>
                </ContextMenuItem>
            )}
            {cbs.onUploadHere && (
                <ContextMenuItem onSelect={cbs.onUploadHere}>{t("files:menu.upload")}</ContextMenuItem>
            )}
            {cbs.onOpenInTerminal && (
                <ContextMenuItem onSelect={cbs.onOpenInTerminal}>
                    {t("files:menu.terminal")}
                </ContextMenuItem>
            )}
            <ContextMenuSeparator />
            {/* Paste is wired-but-disabled until clipboard work lands;
                seeing it greyed-out is better UX than the menu being
                missing the OS-conventional item. */}
            <ContextMenuItem disabled>{t("files:menu.paste")}</ContextMenuItem>
        </>
    );
}
