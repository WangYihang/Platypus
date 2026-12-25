import { type Dispatch, type SetStateAction } from "react";

import { listServers, setActiveServerId, severalServers } from "@/lib/servers";
import { usePreference } from "@/lib/preferences";
import { focusSearch, useShortcuts } from "@/lib/shortcuts";

type Toggle = Dispatch<SetStateAction<boolean>>;

/** The shortcuts of every page. In a terminal they are the shell's. */
export function useShellShortcuts(setPalette: Toggle, setOverview: Toggle) {
    const [singleKeys] = usePreference("ui.singleKeys");
    useShortcuts({
        "general.overview": singleKeys && (() => setOverview(true)),
        "general.palette": () => setPalette((open) => !open),
        "general.search": singleKeys && focusSearch,
        "general.server": severalServers() && ((e) => {
            const server = listServers()[Number(e.code.at(-1)) - 1];
            if (!server) return false;
            setActiveServerId(server.id);
        }),
    });
}
