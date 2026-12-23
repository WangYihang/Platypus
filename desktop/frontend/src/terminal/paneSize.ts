export interface Size {
    cols: number;
    rows: number;
}

/** For a shell whose pane is not laid out yet. */
const UNKNOWN: Size = { cols: 80, rows: 24 };
const STEADY_MS = 100;

/**
 * tellPaneSize tells a shell the size of its pane, however small that is.
 * While a pane opens or is dragged it passes through sizes that would
 * rearrange the shell and stay in the recording, so a new one counts once
 * it has been the same for a moment. measure gives nothing while the pane
 * is hidden.
 */
export function tellPaneSize(measure: () => Size | undefined, send: (size: Size) => void) {
    let told: Size | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tell = (size: Size) => {
        if (told?.cols === size.cols && told.rows === size.rows) return;
        told = size;
        send(size);
    };
    // The server starts the shell with the first size it is told.
    tell(measure() ?? UNKNOWN);
    return {
        changed() {
            clearTimeout(timer);
            timer = setTimeout(() => {
                const size = measure();
                if (size) tell(size);
            }, STEADY_MS);
        },
        stop: () => clearTimeout(timer),
    };
}
