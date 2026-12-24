import type { ComponentProps } from "react";

import type { FileEntryDTO } from "../../../platform/App.web";
import type { CreateActions } from "./AddMenu";
import type FileContextMenu from "./FileContextMenu";
import { DRIVES, hasModes } from "./paths";

type MenuProps = Omit<ComponentProps<typeof FileContextMenu>, "children">;

// The parts of FileContextMenu's props that depend on what was
// right-clicked (#414: one menu for the whole listing).
export type TargetMenuProps = Pick<
    MenuProps,
    "variant" | "onOpen" | "onEdit" | "onRename" | "onChmod" | "onCopyPath" | "onCopyName" | "onOpenInTerminal"
>;

export interface ListingMenuActions {
    open: (entry: FileEntryDTO) => void;
    edit: (entry: FileEntryDTO) => void;
    isEditable: (entry: FileEntryDTO) => boolean;
    // Undefined when the caller may not change files.
    rename?: () => void;
    chmod?: () => void;
    copyPath: (entry: FileEntryDTO) => void;
    copyName: (entry: FileEntryDTO) => void;
    // Undefined when no terminal is available.
    openInTerminal?: (entry?: FileEntryDTO) => void;
}

// What the caller may do to files besides reading them.
export interface FileRights {
    canWrite: boolean;
    canDelete: boolean;
}

interface FileChanges {
    rename: () => void;
    chmod: () => void;
    move: (from: FileEntryDTO, toDir: string) => void;
    create: CreateActions;
    remove: () => void;
}

// rightsAt are those the caller has in the directory: there is nothing to
// change in the list of drives.
export function rightsAt(dir: string, { canWrite, canDelete }: FileRights): FileRights {
    const files = dir !== DRIVES;
    return { canWrite: canWrite && files, canDelete: canDelete && files };
}

// allowedChanges are those the caller may make in the directory; the others
// are missing.
export function allowedChanges(
    dir: string,
    { canWrite, canDelete }: FileRights,
    { remove, chmod, ...write }: FileChanges,
): Partial<FileChanges> {
    return { ...(canWrite && write), ...(canWrite && hasModes(dir) && { chmod }), ...(canDelete && { remove }) };
}

// menuTargetsOf is what a row menu acts on: the whole selection when
// the right-clicked entry is part of it, else just that entry.
export function menuTargetsOf(
    entry: FileEntryDTO | null,
    selected: Set<string>,
    selectedEntries: FileEntryDTO[],
): FileEntryDTO[] {
    if (!entry) return [];
    return selected.has(entry.name) && selectedEntries.length > 0 ? selectedEntries : [entry];
}

// targetMenuProps picks the menu for a right-click: the row menu over
// `entry` (acting on `targets`), or the empty-area menu when it is
// null. Rename, chmod and edit are offered for a single target only;
// "Open in terminal here" for a directory or the blank area.
export function targetMenuProps(
    entry: FileEntryDTO | null,
    targets: FileEntryDTO[],
    a: ListingMenuActions,
): TargetMenuProps {
    const terminal = a.openInTerminal;
    if (!entry) {
        return { variant: { kind: "empty" }, onOpenInTerminal: terminal && (() => terminal()) };
    }
    const single = targets.length === 1;
    return {
        variant: { kind: "row", entries: targets },
        onOpen: () => a.open(entry),
        onEdit: single && a.isEditable(entry) ? () => a.edit(entry) : undefined,
        onRename: single ? a.rename : undefined,
        onChmod: single ? a.chmod : undefined,
        onCopyPath: () => a.copyPath(entry),
        onCopyName: () => a.copyName(entry),
        onOpenInTerminal: terminal && entry.isDir ? () => terminal(entry) : undefined,
    };
}
