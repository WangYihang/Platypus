import { useRef } from "react";

// Radix returns focus to a dialog's own <Trigger>. Most dialogs here are
// opened by state instead, so without this focus falls back to the top of
// the page. A dialog opened from a menu item goes back to the menu's
// button, because the item is gone by then.
export function useReturnFocus() {
    const opener = useRef<HTMLElement | null>(null);
    return {
        onOpenAutoFocus: () => {
            const active = document.activeElement as HTMLElement | null;
            const menuButton = active?.closest("[role=menu]")?.getAttribute("aria-labelledby");
            opener.current = menuButton ? document.getElementById(menuButton) : active;
        },
        onCloseAutoFocus: (e: Event) => {
            if (!opener.current?.isConnected || opener.current === document.body) return;
            e.preventDefault();
            opener.current.focus();
        },
    };
}
