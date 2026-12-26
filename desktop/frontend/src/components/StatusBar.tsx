import { Link } from "react-router-dom";

import StatusDot from "@/components/StatusDot";
import { humanizeError } from "@/lib/humanizeError";
import { fullVersion } from "@/lib/build";
import { defaultServerURL, hostnameFromURL } from "@/lib/servers";
import { useAccess } from "@/lib/useAccess";
import { useServerPing, useServerURL } from "@/lib/useServerPing";

import AdminNotices from "./AdminNotices";
import NewBuild from "./NewBuild";
import RunningTasks from "./RunningTasks";
import { TransfersButton } from "./TransfersDrawer";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

// StatusBar is the last row of every page: whether the server answers and
// how fast, and on the right what is running in the background, bulk
// tasks and transfers, and the version of the server. The server's own metrics are on the
// Admin page.
export default function StatusBar() {
    const t = useT();
    const url = useServerURL();
    const ping = useServerPing();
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
                    {ping.data.ms} ms
                </span>
            )}
            <span className="ml-auto flex items-center gap-4">
                {ping.data !== undefined && url === defaultServerURL() && <NewBuild build={ping.data.build} />}
                <AdminNotices />
                <RunningTasks />
                <TransfersButton />
                {ping.data !== undefined && <Version of={fullVersion(ping.data.build)} />}
            </span>
        </footer>
    );
}

function Version({ of }: { of: string }) {
    const t = useT();
    const title = t("common:status.version");
    const look = "shrink-0 tabular-nums max-md:hidden";
    if (!useAccess().can("admin:settings")) return <span className={look} title={title}>{of}</span>;
    return <Link to="/admin/server" className={`${look} hover:text-text-primary hover:underline`} title={title}>{of}</Link>;
}
