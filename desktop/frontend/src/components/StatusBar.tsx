import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import StatusDot from "@/components/StatusDot";
import { getServerInfo } from "@/lib/api";
import { getSession, onActiveChange, onSessionChange } from "@/lib/auth";
import { humanizeError } from "@/lib/humanizeError";
import { hostnameFromURL } from "@/lib/servers";
import { NOT_OF_PAGE } from "@/lib/refreshPage";

import RunningTasks from "./RunningTasks";
import { TransfersButton } from "./TransfersDrawer";

const PING_MS = 5_000;

function useServerURL(): string {
    const [url, setURL] = useState(() => getSession()?.serverURL ?? "");
    useEffect(() => {
        const read = () => setURL(getSession()?.serverURL ?? "");
        const off = [onSessionChange(read), onActiveChange(read)];
        return () => off.forEach((f) => f());
    }, []);
    return url;
}

// StatusBar is the last row of every page: whether the server answers and
// how fast, and on the right what is running in the background: bulk
// tasks and transfers. The server's own metrics are on the
// Admin page.
export default function StatusBar() {
    const url = useServerURL();
    const ping = useQuery({
        queryKey: ["serverPing", url],
        queryFn: async () => {
            const start = performance.now();
            await getServerInfo();
            return Math.round(performance.now() - start);
        },
        refetchInterval: PING_MS,
        meta: NOT_OF_PAGE,
        retry: false,
    });
    const server = hostnameFromURL(url);
    const lost = ping.isError;
    return (
        <footer
            aria-label="Status"
            data-testid="status-bar"
            className="flex h-8 shrink-0 items-center gap-6 overflow-hidden border-t border-border bg-rail px-4 text-xs whitespace-nowrap text-text-secondary md:px-8"
        >
            <span
                role="status"
                className="flex min-w-0 items-center gap-2"
                title={lost ? humanizeError(ping.error) : undefined}
            >
                <StatusDot size={6} tone={lost ? "danger" : ping.data === undefined ? "neutral" : "success"} />
                <span className="truncate">
                    {lost ? "Cannot reach" : ping.data === undefined ? "Connecting to" : "Connected"}
                    <span className={lost || ping.data === undefined ? undefined : "max-md:hidden"}>
                        {lost || ping.data === undefined ? ` ${server}` : ` to ${server}`}
                    </span>
                </span>
            </span>
            {!lost && ping.data !== undefined && (
                <span className="tabular-nums" title="The server's answer time">
                    {ping.data} ms
                </span>
            )}
            <span className="ml-auto flex items-center gap-4">
                <RunningTasks />
                <TransfersButton />
            </span>
        </footer>
    );
}
