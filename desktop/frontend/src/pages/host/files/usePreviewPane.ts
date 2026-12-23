import { useCallback, useMemo } from "react";

import { usePreference } from "../../../lib/preferences";

// Whether the preview is open, as a preference.

export interface PreviewPane {
    open: boolean;
    setOpen: (open: boolean) => void;
    toggle: () => void;
    close: () => void;
}

export function usePreviewPane(): PreviewPane {
    const [open, setOpen] = usePreference("ui.files.previewOpen");
    const toggle = useCallback(() => setOpen(!open), [open, setOpen]);
    const close = useCallback(() => setOpen(false), [setOpen]);
    // Memoised for the same reason as useDirectory: consumers put this
    // object in dependency arrays, and a fresh literal per render makes
    // every one of them re-run forever.
    return useMemo(
        () => ({ open, setOpen, toggle, close }),
        [open, setOpen, toggle, close],
    );
}
