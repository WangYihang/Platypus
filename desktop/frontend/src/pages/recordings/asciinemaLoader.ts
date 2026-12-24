// Loads asciinema-player, some 150 KB, at the first preview. It is bundled and not from a
// CDN, which an offline network or the Content-Security-Policy would block.

interface PlayerOptions {
    cols?: number;
    rows?: number;
    autoPlay?: boolean;
    loop?: boolean;
    speed?: number;
    idleTimeLimit?: number;
    theme?: string;
    poster?: string;
    fit?: "width" | "height" | "both" | "false" | false | undefined;
    terminalFontSize?: string;
    terminalLineHeight?: number;
    /** Seconds, and a text for the mark on the time line. */
    markers?: [number, string][];
}

export interface AsciinemaPlayer {
    dispose?: () => void;
    /** Seconds of the recording. */
    getCurrentTime: () => number | undefined;
}

export interface AsciinemaPlayerAPI {
    create(
        src: string | { url: string } | { data: string | Response | unknown[] },
        target: HTMLElement,
        opts?: PlayerOptions,
    ): AsciinemaPlayer;
}

let loadPromise: Promise<AsciinemaPlayerAPI> | null = null;

// loadAsciinemaPlayer returns the asciinema-player module's `create`
// API once the JS chunk + CSS are loaded. Cached: subsequent calls
// resolve immediately.
export function loadAsciinemaPlayer(): Promise<AsciinemaPlayerAPI> {
    if (typeof window === "undefined") {
        // i18n-ignore: only without a browser
        return Promise.reject(new Error("asciinema-player requires a browser"));
    }
    if (loadPromise) return loadPromise;

    loadPromise = Promise.all([
        import("asciinema-player"),
        // Side-effect CSS import; Vite emits it as a stylesheet asset
        // alongside the lazy JS chunk.
        import("asciinema-player/dist/bundle/asciinema-player.css"),
    ]).then(([mod]) => ({ create: mod.create } as AsciinemaPlayerAPI));
    return loadPromise;
}
