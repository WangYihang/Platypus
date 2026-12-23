import { ENTRY_NAME_ATTR } from "./useRowDropTarget";

// Whether the shortcuts of the file browser must leave a key alone: in an input, a
// textarea, a contenteditable, a role="textbox" or CodeMirror, and always while the editor
// is open, wherever the focus is.
export function shouldSkipBrowserShortcut(
    target: EventTarget | null,
    hasOpenEditor: boolean,
): boolean {
    if (hasOpenEditor) return true;
    if (!target || !(target instanceof Element)) return false;
    if (target.matches("input, textarea")) return true;
    if (
        target.matches(
            '[contenteditable], [contenteditable="true"], [role="textbox"]',
        )
    ) {
        return true;
    }
    if (target.closest(".cm-editor, .cm-content, [contenteditable]")) {
        return true;
    }
    return false;
}

// ownKey is whether what has the keyboard takes this key itself: Enter and
// Space press a button, follow a link or choose from a menu, and everything
// in a dialog is the dialog's. A tile of the grid is a button too, but
// stands for its file.
function ownKey(ev: KeyboardEvent): boolean {
    if (ev.defaultPrevented) return true;
    if (!(ev.target instanceof Element)) return false;
    if (ev.target.closest("[role=dialog], [role=alertdialog], [role=menu]")) return true;
    const control = ev.target.closest("a, button, select, [role=combobox], [role=separator]");
    return (ev.key === "Enter" || ev.key === " ") && !!control && !control.hasAttribute(ENTRY_NAME_ATTR);
}

// What the caller may do to files besides reading them.
export interface FileRights {
    canWrite: boolean;
    canDelete: boolean;
}

// skipShortcut also leaves out the shortcuts for what the caller may not do.
export function skipShortcut(ev: KeyboardEvent, hasOpenEditor: boolean, { canWrite, canDelete }: FileRights): boolean {
    if (ownKey(ev) || shouldSkipBrowserShortcut(ev.target, hasOpenEditor)) return true;
    if (ev.key === "Delete") return !canDelete;
    if (ev.key === "F2") return !canWrite;
    return !canWrite && (ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === "n";
}
