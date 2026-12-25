const FIELDS =
    "input:not([type=checkbox], [type=radio], [type=button], [type=submit]), textarea, select, " +
    "[contenteditable]:not([contenteditable=false]), [role=textbox], [role=combobox], .cm-editor, .xterm";
const LAYERS = "[role=dialog], [role=alertdialog], [role=menu], [role=listbox]";

/** Whether what has the keyboard is typed in. */
export const typing = (target: EventTarget | null) => target instanceof Element && target.closest(FIELDS) !== null;

/** Whether the keys belong to a field, an editor, a terminal, a menu or a dialog. */
export const busy = (target: EventTarget | null) =>
    typing(target) ||
    (target instanceof Element && target.closest(LAYERS) !== null) ||
    // A dialog that hides the page: a click beside its fields takes the focus out of it.
    document.querySelector("[data-aria-hidden=true]") !== null;
