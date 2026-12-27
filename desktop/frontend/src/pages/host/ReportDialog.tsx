import { type ReactNode, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import CheckboxLabel from "@/components/CheckboxLabel";
import FormDialog from "@/components/FormDialog";
import type { StillHere } from "@/components/useAction";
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
import { finishedJob } from "@/lib/api/resumable_jobs";
import { ApiError } from "@/lib/apiError";
import { hostName } from "@/lib/hostName";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { sentences } from "@/lib/sentence";
import { uuid } from "@/lib/uuid";
import { translated, useT } from "@/i18n";

async function readList(pid: string, hid: string, section: string) {
    const { hosts } = await readHostLists(pid, section, [hid]);
    const error = hosts.find((h) => h.error)?.error;
    if (error) throw new Error(error);
}

// How to get a section's data from the host now. Alerts are always current.
const REFRESH: Record<string, (pid: string, hid: string, section: string) => Promise<unknown>> = {
    findings: (pid, hid) => rescanHost(pid, hid).then((job) => finishedJob(pid, job)),
    config: (pid, hid) => reauditHost(pid, hid).then((job) => finishedJob(pid, job)),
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
// says beforehand what will be in it and how old that is. Then it leads to the
// list, where the report is once it is made.
export default function ReportDialog({ host, canRefresh, onClose }: Props) {
    const t = useT();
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

    // Sending the same choice again, because no answer came, has the same id.
    const sent = useRef({ id: "", choice: "" });

    async function create(here: StillHere) {
        const request = { sections: chosen.length < permitted.length ? chosen : undefined, commands, values };
        const choice = JSON.stringify(request);
        if (sent.current.choice !== choice) sent.current = { id: uuid(), choice };
        try {
            await createHostReport(pid, host.id, { id: sent.current.id, ...request });
        } catch (e) {
            throw e instanceof ApiError ? e : new Error(t("host:report.noAnswer"), { cause: e });
        }
        void client.invalidateQueries({ queryKey: qk.bulkTasks(pid) });
        if (!here()) return;
        onClose();
        void navigate(hostHref(project.slug, host.id, "reports"), { state: { report: sent.current.id } });
    }

    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={t("host:report.title", { host: hostName(host) })}
            description={t("host:report.what")}
            submitLabel={t("host:report.create")}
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
                <StateView state="loading" what={t("host:report.theSections")} error={contents.error} onRetry={contents.refetch} />
            )}
            <div className="space-y-1">
                <div className="flex flex-wrap gap-x-6 gap-y-1">
                    <CheckboxLabel checked={commands} onChange={setCommands}>
                        {t("host:report.commands")}
                    </CheckboxLabel>
                    <CheckboxLabel checked={values} onChange={setValues} disabled={!mayValues}>
                        {t("host:report.values")}
                    </CheckboxLabel>
                </div>
                {contents.data && !mayValues && (
                    <p className="text-xs text-text-secondary">
                        {t("host:report.valuesDenied")}
                    </p>
                )}
                <p className="text-xs text-text-secondary">
                    {t("host:report.masked")}
                </p>
            </div>
        </FormDialog>
    );
}

const titleOf = (s: ReportSection) => translated("host:report.sections", s.section, s.title);

const notesOf = (s: ReportSection) => (s.notes ?? []).map((note, i) => sentences(note, s.note_texts?.[i] ?? undefined));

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
                    <span className={s.state === "not_permitted" ? "text-text-muted" : "text-text-primary"}>{titleOf(s)}</span>
                </CheckboxLabel>
                <p className="pl-6 text-xs wrap-anywhere text-text-secondary sm:pl-0 sm:text-right" title={notesOf(s).join("\n") || undefined}>
                    <SectionState section={s} />
                </p>
            </div>
            {refresh}
        </li>
    );
}

function SectionState({ section: s }: { section: ReportSection }) {
    const t = useT();
    if (s.state === "not_permitted") return t("host:report.sectionDenied", { permission: s.needs ?? "" });
    if (!s.collected_at_unix) return [t("host:report.noData"), ...notesOf(s)].join(t("common:space"));
    if (s.section === "alerts") return t("host:report.current");
    return (
        <>
            <RelativeTime value={new Date(s.collected_at_unix * 1000)} />
            {s.old && <span className="text-warning">{t("host:report.old")}</span>}
            {s.incomplete && t("host:report.incomplete")}
        </>
    );
}

// Refresh asks the host for the section's data. What shows that data
// elsewhere is reloaded with it.
function Refresh({ host, section: s }: { host: Host; section: ReportSection }) {
    const t = useT();
    const client = useQueryClient();
    const { section } = s;
    const title = titleOf(s);
    const load = REFRESH[section];
    const run = useMutation({
        mutationFn: async () => load?.(host.project_id, host.id, section),
        onError: (e) => toast.error(t("host:report.collectFailed", { section: title, error: humanizeError(e) })),
        onSettled: () =>
            client.invalidateQueries({ predicate: (q) => q.queryKey[1] === host.project_id && q.queryKey[2] === host.id }),
    });
    if (!load) return null;
    return (
        <IconButton label={t("host:report.collect", { section: title })} icon={<RefreshCw />} loading={run.isPending} onClick={() => run.mutate()} />
    );
}
