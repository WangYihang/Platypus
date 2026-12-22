import { useEffect, useState } from "react";

import { basePath, parentPath } from "./paths";

// useAskedFile starts the file browser at a file: in its directory, with a
// search for its name, and the preview open. The browser selects it once the
// directory is listed. A file that is gone shows as a search without a match.
export function useAskedFile(file: string | undefined, openPreview: (open: boolean) => void) {
    const name = file ? basePath(file) : "";
    const [wanted, setWanted] = useState(name);
    useEffect(() => {
        if (file) openPreview(true);
    }, [file, openPreview]);
    return {
        name,
        dir: file ? parentPath(file) : undefined,
        // A hidden file shows for as long as the search is for it.
        showHidden: (pref: boolean, search: string) => pref || (name.startsWith(".") && search === name),
        // take is the file if it is among the listed ones, the first time.
        take: (listed: ReadonlySet<string>) => {
            if (!wanted || !listed.has(wanted)) return null;
            setWanted("");
            return wanted;
        },
    };
}
