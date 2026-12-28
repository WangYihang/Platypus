import { useSyncExternalStore } from "react";

/** Less is a bar of the browser. */
const LEAST_KEYBOARD = 120;

function subscribe(onChange: () => void) {
    const view = window.visualViewport;
    view?.addEventListener("resize", onChange);
    view?.addEventListener("scroll", onChange);
    document.addEventListener("focusin", onChange);
    return () => {
        view?.removeEventListener("resize", onChange);
        view?.removeEventListener("scroll", onChange);
        document.removeEventListener("focusin", onChange);
    };
}

let forTerminal = false;

function room(): string {
    const view = window.visualViewport;
    const open = !!view && document.documentElement.clientHeight - view.height * view.scale >= LEAST_KEYBOARD;
    // Until the keyboard is gone: a button that takes the focus must not move away before its click.
    forTerminal = open && (forTerminal || !!document.activeElement?.closest("[data-testid=terminal-dock] .xterm"));
    return forTerminal ? `${view!.offsetTop} ${view!.height}` : "";
}

/** The part of the page above the keyboard of a phone that came for a terminal, else undefined.
 *  The keyboard lies over the page, which does not get smaller by itself. */
export function useKeyboardRoom(): { top: number; height: number } | undefined {
    const now = useSyncExternalStore(subscribe, room);
    if (!now) return undefined;
    const [top, height] = now.split(" ").map(Number) as [number, number];
    return { top, height };
}
