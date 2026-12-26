import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { getServerInfo } from "@/lib/api";
import { getSession, onActiveChange, onSessionChange } from "@/lib/auth";
import type { Build } from "@/lib/build";
import { NOT_OF_PAGE } from "@/lib/refreshPage";

const PING_MS = 5_000;

export function useServerURL(): string {
    const [url, setURL] = useState(() => getSession()?.serverURL ?? "");
    useEffect(() => {
        const read = () => setURL(getSession()?.serverURL ?? "");
        const off = [onSessionChange(read), onActiveChange(read)];
        return () => off.forEach((f) => f());
    }, []);
    return url;
}

/** Asks the server every few seconds how it is: how long the answer took in milliseconds,
 *  what keeps it from saving anything, and which build it is. */
export function useServerPing() {
    const url = useServerURL();
    return useQuery({
        queryKey: ["serverPing", url],
        queryFn: async () => {
            const start = performance.now();
            const info = await getServerInfo();
            const build: Build = { version: info.version, edition: info.edition };
            return { ms: Math.round(performance.now() - start), cannotSave: info.cannot_save, build };
        },
        refetchInterval: PING_MS,
        meta: NOT_OF_PAGE,
        retry: false,
    });
}
