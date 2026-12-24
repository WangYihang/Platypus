import { type Dispatch, type SetStateAction } from "react";

import { listServers, setActiveServerId } from "@/lib/servers";
import { focusSearch, useShortcuts } from "@/lib/shortcuts";

type Toggle = Dispatch<SetStateAction<boolean>>;

/** The shortcuts of every page. In a terminal they are the shell's. */
export function useShellShortcuts(setPalette: Toggle, setOverview: Toggle) {
    useShortcuts({
        "general.overview": () => setOverview(true),
        "general.palette": () => setPalette((open) => !open),
        "general.search": focusSearch,
        "general.server": (e) => {
            const server = listServers()[Number(e.code.at(-1)) - 1];
            if (!server) return false;
            setActiveServerId(server.id);
        },
    });
}
