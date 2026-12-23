// What had the keyboard or was pressed, newest last. Safari does not focus
// a button that is clicked, so what was pressed counts as well.
let used: HTMLElement[] = [];
const REMEMBERED = 10;
const CONTROLS = "button, a[href], input, textarea, select, [tabindex]";

function remember(e: Event) {
    const control = (e.target as Element | null)?.closest?.<HTMLElement>(CONTROLS);
    if (!control) return;
    used = [...used.filter((el) => el.isConnected && el !== control), control].slice(-REMEMBERED);
}
document.addEventListener("focusin", remember, { capture: true });
document.addEventListener("pointerdown", remember, { capture: true });

/** The control used last that is still there, outside of `except`. */
export function lastUsed(except?: Element | null): HTMLElement | null {
    return used.findLast((el) => el.isConnected && !except?.contains(el)) ?? null;
}

/** focusOr gives the keyboard to an element, or to the page if it is gone. */
export function focusOr(el: HTMLElement | null | undefined) {
    if (el?.isConnected) el.focus();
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
