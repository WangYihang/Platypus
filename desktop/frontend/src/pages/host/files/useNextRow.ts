import { useEffect, useRef } from "react";

import type { FileEntryDTO } from "@/platform/App.web";
import { basename } from "@/lib/format";
import { only } from "@/lib/list";
import { parentPath } from "./paths";

/**
 * useNextRow finds the row that gets the keyboard when the one that had it is
 * gone: in another folder the folder one came out of, or the first; after a
 * new name the selected one.
 */
export function useNextRow(entries: readonly FileEntryDTO[], path: string, selected: ReadonlySet<string>) {
    // The entries stay those of the folder before until the new ones are here.
    const shown = useRef({ entries, path });
    useEffect(() => {
        if (shown.current.entries !== entries) shown.current = { entries, path };
    }, [entries, path]);
    return (lines: HTMLElement[]) => {
        const from = shown.current.path;
        const name = from !== path && parentPath(from) === path ? basename(from) : only([...selected]);
        return lines.find((l) => l.dataset.row === name) ?? (from === path ? undefined : lines[0]);
    };
}
