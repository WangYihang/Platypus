import { useState } from "react";

import { useBeforeRefresh } from "@/lib/refreshPage";
import { usesMuch } from "@/lib/usage";

import type { HostTree } from "./hostTree";

/**
 * useHigh is which hosts used much when the page was opened or refreshed, or
 * when a host last came or went. It is not what they use now: their cards
 * would change places each minute.
 */
export function useHigh(tree: HostTree): ReadonlySet<string> {
    const hosts = tree.hosts.map((h) => `${h.id} ${h.state}`).join();
    const find = () => ({ hosts, high: new Set(tree.hosts.filter((h) => usesMuch(h.machine.usage)).map((h) => h.id)) });
    const [found, setFound] = useState(find);
    // The answer that a refresh replaces.
    const [old, setOld] = useState<HostTree>();
    useBeforeRefresh(() => setOld(tree));
    if (found.hosts === hosts && (!old || old === tree)) return found.high;
    const now = find();
    setFound(now);
    setOld(undefined);
    return now.high;
}
