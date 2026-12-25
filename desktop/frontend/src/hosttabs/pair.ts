import { createContext, useContext, useEffect, useState } from "react";

import { useFront } from "@/lib/front";

interface Pair {
    values: Readonly<Record<string, unknown>>;
    set: (name: string, value: unknown) => void;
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
        if (begins) pair.set(name, own);
    }, [begins, pair, name, own]);
    return [
        shared ?? own,
        (value) => {
            setOwn(value);
            pair?.set(name, value);
        },
    ];
}
