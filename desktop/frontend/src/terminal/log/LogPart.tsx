import { useQuery } from "@tanstack/react-query";

import CopyButton from "@/components/CopyButton";
import OptionSelect from "@/components/OptionSelect";
import StateView from "@/components/StateView";
import { useShell } from "@/layout/ProjectShell";
import { useRouteHost } from "@/layout/useRouteHost";
import { listPreparations } from "@/lib/api";
import { useHost } from "@/lib/queries/hosts";
import { qk } from "@/lib/queryKeys";
import { logText, preparationLines } from "@/preparation/log";
import { usePreparation } from "@/preparation/usePreparation";
import { useT } from "@/i18n";

import DockControls from "../DockControls";
import PanelTabs from "../PanelTabs";
import { type LogHost, logHost, useTerminals } from "../terminals";
import LogLines from "./LogLines";

const TRIGGER = "min-w-0 gap-1 border-transparent px-2 py-0 text-xs shadow-none data-[size=sm]:h-7 dark:bg-transparent";

/** LogPart is the log of a host in the dock: that of the page, or on a page
 *  without a host the one that is chosen. */
export default function LogPart({ toggle }: { toggle: () => void }) {
    const t = useT();
    const { project } = useShell();
    const { log, maximized } = useTerminals();
    const page = useRouteHost();
    const hosts = useLogHosts(project?.id ?? log.host?.projectID);
    const host = page.hostID ? page.host && logHost(page.host) : (hosts.find((h) => h.id === log.host?.id) ?? hosts[0]);
    const read = useLog(host);
    return (
        <div className="flex min-h-0 flex-1 flex-col">
            <div className="flex h-9 shrink-0 items-center gap-1 px-2 md:px-6">
                <PanelTabs />
                <span className="ml-auto flex min-w-0 items-center">
                    {host && !page.hostID && <HostSelect hosts={hosts} value={host} />}
                    {/* The page, which names the host, is covered. */}
                    {host && page.hostID && maximized && <span className="truncate px-2 text-xs text-text-secondary">{host.name}</span>}
                    {read.lines.length > 0 && <CopyButton iconOnly text={logText(read.lines)} label={t("hostLog:copy")} />}
                </span>
                <DockControls toggle={toggle} />
            </div>
            {host && read.lines.length > 0 ? <Lines key={`${host.id} ${log.round}`} host={host} read={read} /> : <NoLines hasHost={!!host || !!page.hostID} read={read} />}
        </div>
    );
}

type Read = ReturnType<typeof useLog>;

/** What was done on a host, and is still being done. */
function useLog(host: LogHost | undefined) {
    const { data: row } = useHost(host?.projectID ?? "", host?.id ?? "");
    const { data, error, refetch } = usePreparation(host && { id: host.id, project_id: host.projectID, preparing: row?.preparing }, true);
    return { data, error, refetch, lines: data ? preparationLines(data) : [] };
}

function Lines({ host, read: { data, lines } }: { host: LogHost; read: Read }) {
    const t = useT();
    const asked = useTerminals((s) => s.log.round);
    const round = data?.rounds.find((r) => r.id === asked);
    return <LogLines lines={lines} from={round?.started_at} label={t("hostLog:of", { host: host.name })} note={asked && !round && t("hostLog:gone")} />;
}

function NoLines({ hasHost, read }: { hasHost: boolean; read: Read }) {
    const t = useT();
    return (
        <div className="flex min-h-0 flex-1 flex-col justify-center overflow-auto border-t border-border bg-main">
            {!hasHost || read.data ? (
                <StateView state="empty" title={t("hostLog:none")} description={t(hasHost ? "hostLog:noneRound" : "hostLog:noHost")} />
            ) : (
                <StateView state="loading" error={read.error} onRetry={read.refetch} />
            )}
        </div>
    );
}

function HostSelect({ hosts, value }: { hosts: LogHost[]; value: LogHost }) {
    const t = useT();
    const { log, showLog } = useTerminals();
    return (
        <OptionSelect
            size="sm"
            aria-label={t("hostLog:host")}
            value={value.id}
            onChange={(id) => showLog({ host: hosts.find((h) => h.id === id), channel: log.channel })}
            options={hosts.map((h) => ({ value: h.id, label: h.name }))}
            className={TRIGGER}
        />
    );
}

/** The hosts whose log can be chosen: the one seen last, those with a terminal, and those with a round. */
function useLogHosts(projectID = ""): LogHost[] {
    const { shells, log } = useTerminals();
    const { data = [] } = useQuery({ queryKey: qk.preparations(projectID), queryFn: () => listPreparations(projectID), enabled: projectID !== "" });
    const all: LogHost[] = [
        ...(log.host ? [log.host] : []),
        ...shells.map((s) => logHost(s.host)),
        ...data.map((h) => ({ id: h.host_id, projectID, name: h.name })),
    ];
    return [...new Map(all.filter((h) => h.projectID === projectID).map((h) => [h.id, h])).values()];
}
