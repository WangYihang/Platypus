import { type ReactNode, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import FormDialog from "@/components/FormDialog";
import RelativeTime from "@/components/RelativeTime";
import IconButton from "@/components/IconButton";
import StateView from "@/components/StateView";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref } from "@/layout/nav";
import {
    type Host,
    type ReportSection,
    createHostReport,
    getHostReportContents,
    readHostLists,
    reauditHost,
    refreshHostAuthEvents,
    refreshHostAutostart,
    refreshHostCommandHistory,
    refreshHostContainers,
    refreshHostEnvironment,
    refreshHostSSHAudit,
    rescanHost,
} from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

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
    containers: refreshHostContainers,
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
// says beforehand what will be in it and how old that is. Then it opens it.
export default function ReportDialog({ host, canRefresh, onClose }: Props) {
    const pid = host.project_id;
    const project = useCurrentProject();
    const navigate = useNavigate();
    const client = useQueryClient();
    const contents = useQuery({
        queryKey: qk.hostReportContents(pid, host.id),
        queryFn: () => getHostReportContents(pid, host.id),
        // The ages must be right.
        staleTime: 0,
    });
    const [off, setOff] = useState<ReadonlySet<string>>(new Set());
    const [commands, setCommands] = useState(false);
    const [values, setValues] = useState(false);

    const permitted = contents.data?.sections.filter((s) => s.state !== "not_permitted") ?? [];
    const chosen = permitted.filter((s) => !off.has(s.section)).map((s) => s.section);
    const mayValues = !!contents.data?.can_see_values;

    async function create() {
        const report = await createHostReport(pid, host.id, {
            sections: chosen.length < permitted.length ? chosen : undefined,
            commands,
            values,
        });
        void client.invalidateQueries({ queryKey: qk.hostReports(pid, host.id) });
        onClose();
        void navigate(`${hostHref(project.slug, host.id, "reports")}?report=${report.id}`);
    }

    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={`Report on ${hostName(host)}`}
            description="What the server has stored about this host, in one document. Nothing is asked of the host. The report is kept under Reports and never changes."
            submitLabel="Create report"
            submitDisabled={chosen.length === 0}
            onSubmit={create}
            data-testid="host-report-dialog"
        >
            {contents.data ? (
                <ul className="divide-y rounded-md border">
                    {contents.data.sections.map((s) => (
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
            <div className="space-y-1">
                <div className="flex flex-wrap gap-x-6 gap-y-1">
                    <CheckboxLabel checked={commands} onChange={setCommands}>
                        Include commands
                    </CheckboxLabel>
                    <CheckboxLabel checked={values} onChange={setValues} disabled={!mayValues}>
                        Include environment values
                    </CheckboxLabel>
                </div>
                {contents.data && !mayValues && (
                    <p className="text-xs text-text-secondary">
                        Environment values need the permission inventory:secrets.
                    </p>
                )}
                <p className="text-xs text-text-secondary">
                    Secrets in them are masked by pattern, which can miss one. Read the report before you pass it on.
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
        <IconButton label={`Collect ${title} now`} icon={<RefreshCw />} loading={run.isPending} onClick={() => run.mutate()} />
    );
}
