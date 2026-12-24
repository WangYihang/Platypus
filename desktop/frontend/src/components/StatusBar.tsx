import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import StatusDot from "@/components/StatusDot";
import { getServerInfo } from "@/lib/api";
import { getSession, onActiveChange, onSessionChange } from "@/lib/auth";
import { humanizeError } from "@/lib/humanizeError";
import { hostnameFromURL } from "@/lib/servers";
import { NOT_OF_PAGE } from "@/lib/refreshPage";

import AdminNotices from "./AdminNotices";
import RunningTasks from "./RunningTasks";
import { TransfersButton } from "./TransfersDrawer";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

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
    const t = useT();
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
            aria-label={t("common:status.label")}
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
                    {lost ? (
                        t("common:status.lost", { server })
                    ) : ping.data === undefined ? (
                        t("common:status.connecting", { server })
                    ) : (
                        <Trans k="common:status.connected" values={{ server }} parts={{ to: <span className="max-md:hidden" /> }} />
                    )}
                </span>
            </span>
            {!lost && ping.data !== undefined && (
                <span className="tabular-nums" title={t("common:status.answerTime")}>
                    {ping.data} ms
                </span>
            )}
            <span className="ml-auto flex items-center gap-4">
                <AdminNotices />
                <RunningTasks />
                <TransfersButton />
            </span>
        </footer>
    );
}
