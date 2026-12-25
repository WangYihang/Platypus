import { useEffect, useState, useSyncExternalStore } from "react";

/** What the pages are drawn for, magnified to the size of the display: text of
 *  12 to 28 pixels is then 24 to 56 on one of 1920 × 1080. */
const DESIGN = { width: 960, height: 540 };

const onResize = (changed: () => void) => {
    window.addEventListener("resize", changed);
    return () => window.removeEventListener("resize", changed);
};
const zoomNow = () => Math.max(0.8, Math.min(window.innerWidth / DESIGN.width, window.innerHeight / DESIGN.height));

export const useWallZoom = () => useSyncExternalStore(onResize, zoomNow);

/** Keeps the display from going to sleep, where the browser can. */
export function useAwake() {
    useEffect(() => {
        let lock: WakeLockSentinel | undefined;
        let gone = false;
        // The browser lets go of it whenever the page is hidden.
        const ask = async () => {
            if (document.hidden) return;
            const got = await navigator.wakeLock?.request("screen").catch(() => undefined);
            if (gone) void got?.release();
            else lock = got;
        };
        void ask();
        document.addEventListener("visibilitychange", ask);
        return () => {
            gone = true;
            document.removeEventListener("visibilitychange", ask);
            void lock?.release();
        };
    }, []);
}

/** Calls back when somebody leaves the full screen by the browser's own way. */
export function useFullscreenLeft(left: () => void) {
    useEffect(() => {
        const change = () => document.fullscreenElement === null && left();
        document.addEventListener("fullscreenchange", change);
        return () => document.removeEventListener("fullscreenchange", change);
    }, [left]);
}

const onFullscreen = (changed: () => void) => {
    document.addEventListener("fullscreenchange", changed);
    return () => document.removeEventListener("fullscreenchange", changed);
};
export const useFullscreen = () => useSyncExternalStore(onFullscreen, () => !!document.fullscreenElement);

/** Pixels of the design to the right and down. */
const SHIFTS = [
    [0, 0],
    [2, 1],
    [3, -1],
    [1, -2],
    [-2, -1],
    [-3, 1],
] as const;
const SHIFT_MS = 4 * 60_000;

/** Moves everything a little every few minutes, so that what never changes does
 *  not burn in. */
export function useShift(): string {
    const [at, setAt] = useState(0);
    useEffect(() => {
        const timer = window.setInterval(() => setAt((n) => (n + 1) % SHIFTS.length), SHIFT_MS);
        return () => window.clearInterval(timer);
    }, []);
    const [x, y] = SHIFTS[at]!;
    return `translate(${x}px, ${y}px)`;
}
