import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";

import { getHost } from "@/lib/api";
import { type KeptTerminal, listTerminals } from "@/lib/api/terminals";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";

import { type Kept, useTerminals } from "./terminals";

/** The terminal that the page shows, for the page after a reload: a phone drops one in the
 *  background, and loads it again. */
const LAST = "platypus.terminal";

/** Makes a tab of each terminal of the user that runs, also of those from other devices. */
export function useKept(enabled: boolean) {
    // The same list again counts too: it brings back the tab of one that did not end.
    const { data } = useQuery({ queryKey: qk.terminals(), queryFn: async () => withHosts(await listTerminals()), enabled, staleTime: 0, structuralSharing: false, refetchOnWindowFocus: "always", meta: NOT_OF_PAGE });
    const seeKept = useTerminals((s) => s.seeKept);
    useEffect(() => {
        if (data) seeKept(data, JSON.parse(sessionStorage.getItem(LAST) ?? "null") ?? undefined);
    }, [data, seeKept]);

    const shown = useTerminals((s) => (s.open && s.part === "terminal" ? s.shells.find((shell) => shell.id === s.activeID)?.terminal : undefined));
    const maximized = useTerminals((s) => s.maximized);
    useEffect(() => {
        if (shown) sessionStorage.setItem(LAST, JSON.stringify({ terminal: shown, maximized }));
        else if (data) sessionStorage.removeItem(LAST);
    }, [shown, maximized, data]);
}

/** Without those whose host cannot be read. */
async function withHosts(open: KeptTerminal[]): Promise<Kept[]> {
    const hosts = new Map(open.map((k) => [k.host_id, getHost(k.project_id, k.host_id).catch(() => undefined)]));
    const kept = await Promise.all(open.map(async (k) => ({ k, host: await hosts.get(k.host_id) })));
    return kept.flatMap(({ k, host }) =>
        host ? [{ terminal: k.id, projectID: k.project_id, host, container: k.container_id ? { id: k.container_id, name: k.container ?? k.container_id } : undefined, shell: k.shell, hostUser: k.host_user }] : [],
    );
}
