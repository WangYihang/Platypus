import { useEffect, useState } from "react";

import { basePath, normalizePath, parentPath } from "./paths";

// useAskedFile starts the file browser at a file: in its directory, with a
// search for its name, and the preview open. The browser selects it once the
// directory is listed. With a slash at the end it is a directory. A file that is gone shows as a search without a match.
export function useAskedFile(file: string | undefined, openPreview: (open: boolean) => void) {
    const name = file && !file.endsWith("/") ? basePath(file) : "";
    const [wanted, setWanted] = useState(name);
    useEffect(() => {
        if (name) openPreview(true);
    }, [name, openPreview]);
    return {
        name,
        dir: file ? (name ? parentPath(file) : normalizePath(file)) : undefined,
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
