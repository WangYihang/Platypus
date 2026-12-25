import { useEffect } from "react";

import { type ShellEntry, useTerminals } from "@/terminal/terminals";

const shown = new Map<string, string>();
// A new terminal in the place of one that a restart ended counts as the same.
const placeOf = (s?: ShellEntry) => s?.first ?? s?.id;

/** Each tab brings back the terminal that was in front when it was left, if that still runs. */
export function useShellOfTab(host: string | undefined) {
    useEffect(() => {
        if (!host) return;
        const { shells, activeID } = useTerminals.getState();
        const last = shown.get(host);
        const shell = last && shells.find((s) => placeOf(s) === last);
        if (shell && shell.id !== activeID) useTerminals.setState({ activeID: shell.id });
        return () => {
            const now = useTerminals.getState();
            const place = placeOf(now.shells.find((s) => s.id === now.activeID));
            if (place) shown.set(host, place);
        };
    }, [host]);
}
