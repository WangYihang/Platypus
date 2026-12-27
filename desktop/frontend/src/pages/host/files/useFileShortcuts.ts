import type { FileEntryDTO } from "@/platform/App.web";
import { only } from "@/lib/list";
import { focusSearch, useShortcuts } from "@/lib/shortcuts";
import type { CreateActions } from "./AddMenu";
import { pressesControl } from "./keymap";
import { DRIVES } from "./paths";
import { entryNameAt } from "./useRowDropTarget";
import type { useDirectory } from "./useDirectory";

interface Props {
    active: boolean;
    editing: boolean;
    /** Whether the preview is open, with a file in it. */
    previewing: boolean;
    dir: ReturnType<typeof useDirectory>;
    grid: boolean;
    entries: readonly FileEntryDTO[];
    selected: readonly FileEntryDTO[];
    select: (names: Set<string>) => void;
    goUp: () => void;
    openPathInput: () => void;
    openEntry: (entry: FileEntryDTO) => void;
    togglePreview: (entry: FileEntryDTO) => void;
    /** These three are missing when the caller may not. */
    create?: CreateActions;
    rename?: () => void;
    remove?: () => void;
    closePreview: () => void;
}

/** The shortcuts of the file browser. */
export function useFileShortcuts({ active, editing, previewing, dir, grid, entries, selected, select, create, rename, remove, ...act }: Props) {
    const entryAt = (ev: KeyboardEvent) => entries.find((e) => e.name === entryNameAt(ev.target));
    // With nothing selected it is the file that has the keyboard.
    const onSelection = (ev: KeyboardEvent, run: () => void) => {
        const entry = entryAt(ev);
        if (selected.length === 0 && !entry) return false;
        if (selected.length === 0 && entry) select(new Set([entry.name]));
        run();
        return true;
    };
    const onTile = (ev: KeyboardEvent, run: (entry: FileEntryDTO) => void) => {
        const entry = entryAt(ev) ?? only(selected);
        if (!entry || pressesControl(ev.target)) return false;
        run(entry);
        return true;
    };
    // Not while the editor is open, where Backspace edits the text wherever the focus is.
    const on = active && !(editing && previewing);
    // The rows of the list open and select for themselves.
    const tiles = grid && dir.path !== DRIVES;
    useShortcuts(
        on
            ? {
                  "files.up": act.goUp,
                  "files.back": () => dir.canBack && dir.back(),
                  "files.forward": () => dir.canForward && dir.forward(),
                  "files.path": act.openPathInput,
                  "files.search": dir.path !== DRIVES && focusSearch,
                  // Elsewhere the browser selects the text of the page.
                  "files.selectAll": (ev) => !!entryAt(ev) && (select(new Set(entries.map((e) => e.name))), true),
                  "files.newFolder": create?.onNewFolder,
                  "files.rename": rename && ((ev) => selected.length < 2 && onSelection(ev, rename)),
                  "files.delete": remove && ((ev) => onSelection(ev, remove)),
                  "files.preview": tiles && ((ev) => onTile(ev, act.togglePreview)),
                  "list.open": tiles && ((ev) => onTile(ev, act.openEntry)),
                  "files.closePreview": previewing && act.closePreview,
                  "files.reload": dir.reload,
              }
            : {},
    );
}
