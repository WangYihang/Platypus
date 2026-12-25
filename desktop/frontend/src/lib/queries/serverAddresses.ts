import { useQuery, useQueryClient } from "@tanstack/react-query";

import { listSettings, updateSetting } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { quickTunnel, sameAddress, serverAddress } from "@/lib/serverAddress";
import { useAccess } from "@/lib/useAccess";

const KEY = "server.addresses";
const MAX = 20; // what the server takes

/** For who may change them, the addresses that the server knows, new install
 *  commands having the first; missing is the one of this browser if it is none
 *  of them, and use makes it the first, in place of a quick tunnel. */
export function useServerAddresses() {
    const qc = useQueryClient();
    const here = serverAddress();
    const { data } = useQuery({
        queryKey: qk.adminSettings(),
        queryFn: listSettings,
        enabled: useAccess().can("admin:settings") && here !== "",
        meta: NOT_OF_PAGE,
        retry: false,
    });
    const known = (data?.find((d) => d.key === KEY)?.effective ?? undefined) as string[] | undefined;
    return {
        known,
        missing: known && !known.some((a) => sameAddress(a, here)) ? here : undefined,
        use: async () => {
            await updateSetting(KEY, [here, ...(known ?? []).filter((a, i) => i > 0 || !quickTunnel(a))].slice(0, MAX));
            await Promise.all([qk.adminSettings(), qk.serverInfo()].map((queryKey) => qc.invalidateQueries({ queryKey })));
            return here;
        },
    };
}
