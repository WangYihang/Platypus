// What had the keyboard or was pressed, newest last. Safari does not focus
// a button that is clicked, so what was pressed counts as well.
// As many as a large dialog has controls, so that what opened it stays among them.
let used: HTMLElement[] = [];
const REMEMBERED = 100;
const CONTROLS = "button, a[href], input, textarea, select, [tabindex]";

function remember({ target }: { target: EventTarget | null }) {
    const control = (target as Element | null)?.closest?.<HTMLElement>(CONTROLS);
    if (!control) return;
    used = [...used.filter((el) => el.isConnected && el !== control), control].slice(-REMEMBERED);
}
document.addEventListener("focusin", remember, { capture: true });
document.addEventListener("pointerdown", remember, { capture: true });
// An open menu takes the focus back before its "focusin". What was to get it,
// such as a terminal opened from the menu, has it once the menu has closed.
document.addEventListener("focusout", (e) => remember({ target: e.relatedTarget }), { capture: true });

/** The control used last that is still there, outside of `except`. */
export function lastUsed(except?: Element | null): HTMLElement | null {
    return used.findLast((el) => el.isConnected && !except?.contains(el)) ?? null;
}

/** Another control takes the place of one that is gone. */
export function replaceUsed(gone: HTMLElement, by: HTMLElement) {
    used = used.map((el) => (el === gone ? by : el));
}

/** focusOr gives the keyboard to an element, or to the page if it is gone. */
export function focusOr(el: HTMLElement | null | undefined) {
    // Without a jump of the page, like Radix.
    if (el?.isConnected) el.focus({ preventScroll: true });
    // It may be hidden or disabled by now.
    if (!el || document.activeElement !== el) document.getElementById("main")?.focus();
}

// Radix returns focus to a dialog's own <Trigger>. Most dialogs here are
// opened by state instead, so without this focus falls back to the top of
// the page. The dialog and a menu it was opened from are gone by now, so
// what was used last is what opened it.
export function onCloseAutoFocus(e: Event) {
    e.preventDefault();
    focusOr(lastUsed());
}

// The same for a menu. If what it was opened from is gone, as after a link
// in the menu, the page gets the focus and not what was used before.
export function onMenuCloseAutoFocus(e: Event) {
    e.preventDefault();
    focusOr(used.findLast((el) => !el.closest("[role=menu]")));
}
