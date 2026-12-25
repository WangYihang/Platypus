import { useEffect } from "react";

import { useTerminals } from "@/terminal/terminals";

const shown = new Map<string, string>();

/** Each tab brings back the terminal that was in front when it was left, if that still runs. */
export function useShellOfTab(host: string | undefined) {
    useEffect(() => {
        if (!host) return;
        const { shells, activeID } = useTerminals.getState();
        const last = shown.get(host);
        if (last !== activeID && shells.some((s) => s.id === last)) useTerminals.setState({ activeID: last });
        return () => {
            const now = useTerminals.getState().activeID;
            if (now) shown.set(host, now);
        };
    }, [host]);
}
