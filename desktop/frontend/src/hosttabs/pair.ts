import { createContext, useContext, useEffect, useState } from "react";

import { useFront } from "@/lib/front";

import { PageOfHost } from "./useKeepWorking";

interface Pair {
    values: Readonly<Record<string, unknown>>;
    set: (name: string, next: (before: unknown) => unknown) => void;
}

/** There only for two hosts side by side. */
export const PairContext = createContext<Pair | null>(null);

/** usePairState is useState for what two hosts side by side have in common, such as the
 *  time of their charts. At first it is that of the front one, and each keeps it afterwards. */
export function usePairState<V>(name: string, first: V): [V, (value: V) => void] {
    const pair = useContext(PairContext);
    const front = useFront();
    const [own, setOwn] = useState(first);
    const shared = pair?.values[name] as V | undefined;
    if (shared !== undefined && shared !== own) setOwn(shared);
    const begins = !!pair && front && shared === undefined;
    useEffect(() => {
        if (begins) pair.set(name, () => own);
    }, [begins, pair, name, own]);
    return [
        shared ?? own,
        (value) => {
            setOwn(value);
            pair?.set(name, () => value);
        },
    ];
}

/** usePairMax is the higher one of what the two hosts have, for a scale that fits both.
 *  Alone it is the own one. */
export function usePairMax(name: string, own: number): number {
    const pair = useContext(PairContext);
    const host = useContext(PageOfHost);
    const values = pair?.values[name] as Readonly<Record<string, number>> | undefined;
    const says = !!pair && values?.[host] !== own;
    useEffect(() => {
        if (says) pair.set(name, (before) => ({ ...(before as object), [host]: own }));
    }, [says, pair, name, host, own]);
    return Math.max(own, ...Object.values(values ?? {}));
}
