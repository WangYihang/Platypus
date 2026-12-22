import { type ReactNode, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import FormDialog from "@/components/FormDialog";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import {
    type Host,
    type ReportFormat,
    type ReportSection,
    getHostReport,
    getHostReportContents,
    readHostLists,
    reauditHost,
    refreshHostAuthEvents,
    refreshHostAutostart,
    refreshHostCommandHistory,
    refreshHostEnvironment,
    refreshHostSSHAudit,
    rescanHost,
} from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { saveBlob } from "@/lib/saveBlob";

async function readList(pid: string, hid: string, section: string) {
    const { hosts } = await readHostLists(pid, section, [hid]);
    const error = hosts.find((h) => h.error)?.error;
    if (error) throw new Error(error);
}

// How to get a section's data from the host now. Alerts are always current.
const REFRESH: Record<string, (pid: string, hid: string, section: string) => Promise<unknown>> = {
    findings: (pid, hid) => rescanHost(pid, hid),
    config: (pid, hid) => reauditHost(pid, hid),
    ssh: refreshHostSSHAudit,
    logins: refreshHostAuthEvents,
    autostart: refreshHostAutostart,
    environment: refreshHostEnvironment,
    processes: refreshHostEnvironment,
    history: refreshHostCommandHistory,
    listeners: readList,
    services: readList,
    packages: readList,
};

interface Props {
    host: Host;
    // The host answers, and the caller may ask it for data.
    canRefresh: boolean;
    onClose: () => void;
}

// ReportDialog makes a report on a host from what is stored about it, and
// says beforehand what will be in it and how old that is.
export default function ReportDialog({ host, canRefresh, onClose }: Props) {
    const pid = host.project_id;
    const contents = useQuery({
        queryKey: qk.hostReport(pid, host.id),
        queryFn: () => getHostReportContents(pid, host.id),
        // The ages must be right.
        staleTime: 0,
    });
    const [off, setOff] = useState<ReadonlySet<string>>(new Set());
    const [commands, setCommands] = useState(false);

    const permitted = contents.data?.filter((s) => s.state !== "not_permitted") ?? [];
    const chosen = permitted.filter((s) => !off.has(s.section)).map((s) => s.section);

    async function download(format: ReportFormat) {
        const { blob, filename } = await getHostReport(pid, host.id, {
            format,
            sections: chosen.length < permitted.length ? chosen : undefined,
            commands,
        });
        saveBlob(blob, filename);
        toast.success(`Saved ${filename}`);
        onClose();
    }
    const json = useMutation({
        mutationFn: () => download("json"),
        onError: (e) => toast.error(`Could not make the report: ${humanizeError(e)}`),
    });

    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={`Report on ${hostName(host)}`}
            description="One file with what the server has stored about this host. Nothing is asked of the host, and no copy is kept. For a PDF, open the HTML file and print it."
            submitLabel="Download HTML"
            submitDisabled={chosen.length === 0 || json.isPending}
            onSubmit={() => download("html")}
            extraActions={
                <Button
                    type="button"
                    variant="outline"
                    disabled={chosen.length === 0}
                    loading={json.isPending}
                    onClick={() => json.mutate()}
                >
                    Download JSON
                </Button>
            }
            data-testid="host-report-dialog"
        >
            {contents.data ? (
                <ul className="divide-y rounded-md border">
                    {contents.data.map((s) => (
                        <SectionRow
                            key={s.section}
                            section={s}
                            on={s.state !== "not_permitted" && !off.has(s.section)}
                            onChange={(on) => {
                                const next = new Set(off);
                                if (on) next.delete(s.section);
                                else next.add(s.section);
                                setOff(next);
                            }}
                            refresh={canRefresh && s.state !== "not_permitted" && <Refresh host={host} section={s} />}
                        />
                    ))}
                </ul>
            ) : (
                <StateView state="loading" what="the sections" error={contents.error} onRetry={contents.refetch} />
            )}
            <div>
                <CheckboxLabel checked={commands} onChange={setCommands}>
                    Include commands
                </CheckboxLabel>
                <p className="mt-1 text-xs text-text-secondary">
                    Recorded commands, command lines of processes and what autostart entries run. Passwords can be in
                    them. Values of environment variables are never in a report.
                </p>
            </div>
        </FormDialog>
    );
}

function SectionRow({
    section: s,
    on,
    onChange,
    refresh,
}: {
    section: ReportSection;
    on: boolean;
    onChange: (on: boolean) => void;
    refresh: ReactNode;
}) {
    return (
        <li className="flex items-center justify-between gap-2 px-3 py-1.5">
            <div className="min-w-0 flex-1 gap-3 sm:flex sm:items-center sm:justify-between">
                <CheckboxLabel checked={on} onChange={onChange} disabled={s.state === "not_permitted"}>
                    <span className={s.state === "not_permitted" ? "text-text-muted" : "text-text-primary"}>{s.title}</span>
                </CheckboxLabel>
                <p className="pl-6 text-xs wrap-anywhere text-text-secondary sm:pl-0 sm:text-right" title={s.notes?.join("\n")}>
                    <SectionState section={s} />
                </p>
            </div>
            {refresh}
        </li>
    );
}

function SectionState({ section: s }: { section: ReportSection }) {
    if (s.state === "not_permitted") return `You need the permission ${s.needs}.`;
    if (!s.collected_at_unix) return ["No data.", ...(s.notes ?? [])].join(" ");
    if (s.section === "alerts") return "Current";
    return (
        <>
            <RelativeTime value={new Date(s.collected_at_unix * 1000)} />
            {s.old && <span className="text-warning">, old</span>}
            {s.incomplete && ", incomplete"}
        </>
    );
}

// Refresh asks the host for the section's data. What shows that data
// elsewhere is reloaded with it.
function Refresh({ host, section: { section, title } }: { host: Host; section: ReportSection }) {
    const client = useQueryClient();
    const load = REFRESH[section];
    const run = useMutation({
        mutationFn: () => load(host.project_id, host.id, section),
        onError: (e) => toast.error(`${title}: ${humanizeError(e)}`),
        onSettled: () =>
            client.invalidateQueries({ predicate: (q) => q.queryKey[1] === host.project_id && q.queryKey[2] === host.id }),
    });
    if (!load) return null;
    return (
        <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={`Refresh ${title}`}
            title="Get it from the host now"
            loading={run.isPending}
            onClick={() => run.mutate()}
        >
            <RefreshCw />
        </Button>
    );
}
