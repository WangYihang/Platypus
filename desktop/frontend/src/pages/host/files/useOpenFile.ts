import { useCallback, useState } from "react";

import { useUnsaved } from "@/components/unsaved";
import type { FileEntryDTO } from "@/platform/App.web";

/** The file that the preview shows. While it has changes it stays, whatever is selected. */
export function useOpenFile() {
    const [dirty, setDirty] = useState(false);
    const [shown, setShown] = useState<FileEntryDTO | null>(null);
    const [edition, setEdition] = useState(0);
    const name = shown?.name;
    const askFirst = useUnsaved(dirty, { file: name });
    /** Goes on once the changes are saved or given up. */
    const leaveFile = useCallback(
        (then: () => void) => {
            if (!dirty) return then();
            askFirst(() => {
                setDirty(false);
                setEdition((n) => n + 1); // a new editor, without the changes
                then();
            });
        },
        [dirty, setDirty, askFirst],
    );
    /** What is shown of what the list asks for. */
    function show(wanted: FileEntryDTO | null) {
        const next = dirty ? shown : wanted;
        if (next !== shown) setShown(next);
        return next;
    }
    return { name, edition, setDirty, leaveFile, show };
}
