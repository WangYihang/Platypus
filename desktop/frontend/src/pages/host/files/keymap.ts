import { ENTRY_NAME_ATTR } from "./useRowDropTarget";

// shouldSkipBrowserShortcut decides whether the FileBrowser's global
// keyboard listener should bow out for a particular keystroke.
//
// Two skip reasons:
//
//  1. The user is typing inside a real text-input control —
//     <input>, <textarea>, anything contenteditable, anything with
//     role="textbox", or any descendant of a CodeMirror editor (the
//     editor renders into a contenteditable wrapped under
//     `.cm-editor` / `.cm-content`).
//
//  2. The file editor is open at all. None of the FileBrowser's
//     shortcuts (Backspace = up a directory, F2 = rename,
//     Delete = delete selection, Ctrl/Cmd+N = new folder,
//     Enter = open) make sense while the operator is editing a
//     file, and even a stray focus on the surrounding document
//     should not surface Backspace as "navigate up" while the
//     editor is mounted.
//
// The previous implementation only checked `<input>, <textarea>`,
// which let CodeMirror's contenteditable through. Operators
// reported the editor closing on Backspace, with the FileBrowser
// then jumping up a level — exactly what this guard prevents.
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
