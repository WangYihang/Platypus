import { useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";

import Card from "@/components/Card";
import DataList from "@/components/DataList";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import ViewTabs from "@/components/ViewTabs";
import {
    type HostEnvFile,
    type HostEnvProcess,
    type HostEnvSnapshot,
    getHostEnvironment,
    refreshHostEnvironment,
} from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import CollectNow from "../shared/CollectNow";
import CollectionStatus, { useInventoryStatus } from "../shared/CollectionStatus";
import { field } from "@/components/tableField";
import { RedactionNotice } from "../shared/InventoryNotice";
import { locale, type T, useT } from "@/i18n";

type View = "processes" | "files";
type Variables = Record<string, string>;

// EnvActivity is the stored snapshot of the environment: of every process
// that could be read, and of the system's and the users' startup files. The
// server masks what the caller may not see; RedactionNotice says why.
export default function EnvActivity({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const [chosen, setView] = useState<View>();
    const [params] = useSearchParams();
    const query = useQuery({
        queryKey: qk.hostEnvironment(projectID, hostID),
        queryFn: () => getHostEnvironment(projectID, hostID),
        enabled: active,
        refetchOnWindowFocus: false,
    });
    if (!query.data) {
        return <StateView state="loading" what={t("collected:env.what")} error={query.error} onRetry={query.refetch} />;
    }
    const { snapshot, redaction, masked_values, policy_mode } = query.data;
    const status = <CollectionStatus projectID={projectID} hostID={hostID} kind="environment" active={active} />;
    if (!snapshot) {
        return (
            <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
                {status}
                <StateView
                    state="empty"
                    icon={<KeyRound />}
                    title={t("collected:env.notYet")}
                    description={t("collected:env.notYetWhy")}
                    action={<CollectEnv projectID={projectID} hostID={hostID} />}
                />
            </div>
        );
    }
    // A link to a file, from the changes for example, opens the files.
    const view = chosen ?? (snapshot.files?.some((f) => f.path === params.get("q")) ? "files" : "processes");
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <SnapshotSummary snapshot={snapshot} projectID={projectID} hostID={hostID} />
            {status}
            <RedactionNotice redaction={redaction} policyMode={policy_mode} masked={masked_values} />
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "processes", label: t("collected:env.processes", { n: snapshot.process_count ?? snapshot.processes?.length ?? 0 }) },
                    { value: "files", label: t("collected:env.files", { n: snapshot.file_count ?? snapshot.files?.length ?? 0 }) },
                ]}
            />
            {view === "processes" ? (
                <Processes processes={snapshot.processes ?? NO_ROWS} />
            ) : (
                <Files files={snapshot.files ?? NO_ROWS} />
            )}
        </div>
    );
}

const NO_ROWS: never[] = [];

const count = (vars: Variables = {}) => Object.keys(vars).length;
const words = (...parts: (string | number | undefined)[]) => parts.filter((p) => p !== undefined).join("\n");
const inVariables = (vars: Variables = {}) => Object.entries(vars).flat().join("\n");

const processColumns = (t: T): readonly CompleteColumn<HostEnvProcess>[] => [
    field("name", t("collected:env.process"), {
        primary: true,
        text: (p) => p.name || t("collected:env.unnamed"),
        search: (p) => words(p.name, p.executable, p.cwd),
    }),
    field("pid", "PID", { mono: true, phone: "left" }),
    field("user", t("collected:facts.user"), { filter: true, phone: "right" }),
    field("cmdline", t("collected:facts.commandLine"), { mono: true, cut: true, text: (p) => p.cmdline?.join(" ") || p.executable }),
    {
        id: "variables",
        header: t("collected:env.variables"),
        phone: "beside",
        sort: (p) => count(p.environment),
        search: (p) => inVariables(p.environment),
        cell: (p) => count(p.environment),
    },
];

const fileColumns = (t: T): readonly CompleteColumn<HostEnvFile>[] => [
    field("path", t("collected:facts.file"), { primary: true, mono: true }),
    field("kind", t("collected:facts.kind"), { filter: true, phone: "left" }),
    field("user", t("collected:facts.user"), { filter: true, phone: "right" }),
    {
        id: "variables",
        header: t("collected:env.variables"),
        phone: "beside",
        sort: (f) => count(f.variables),
        search: (f) => inVariables(f.variables),
        cell: (f) => count(f.variables),
    },
];

const PROCESS_FILTERS = ["user"] as const;
const FILE_FILTERS = ["kind", "user"] as const;


function Processes({ processes }: { processes: HostEnvProcess[] }) {
    const t = useT();
    const columns = useMemo(() => processColumns(t), [t]);
    const state = useTableState(PROCESS_FILTERS);
    return (
        <DataTable<HostEnvProcess>
            mode="complete"
            id="env-processes"
            noun="process"
            state={state}
            columns={columns}
            rows={processes}
            rowID={(p) => String(p.pid)}
            detail={(p) => <ProcessDetail proc={p} q={state.q} />}
            search={t("collected:env.search")}
            empty={<StateView state="empty" title={t("collected:env.noProcess")} />}
        />
    );
}

function Files({ files }: { files: HostEnvFile[] }) {
    const t = useT();
    const columns = useMemo(() => fileColumns(t), [t]);
    const state = useTableState(FILE_FILTERS);
    return (
        <DataTable<HostEnvFile>
            mode="complete"
            id="env-files"
            noun="file"
            state={state}
            columns={columns}
            rows={files}
            rowID={(f) => f.path}
            detail={(f) => (
                <div className="grid gap-3">
                    {f.truncated && (
                        <div className="text-warning">
                            {t(f.omitted_variables ? "collected:env.fileCutOmitted" : "collected:env.fileCut", { count: f.omitted_variables ?? 0 })}
                        </div>
                    )}
                    <VariablesTable vars={f.variables} q={state.q} />
                </div>
            )}
            search={t("collected:env.search")}
            empty={<StateView state="empty" title={t("collected:env.noFiles")} />}
        />
    );
}

const mono = (text?: string) => (text ? <Mono>{text}</Mono> : undefined);

function ProcessDetail({ proc, q }: { proc: HostEnvProcess; q: string }) {
    const t = useT();
    return (
        <div className="grid gap-3">
            <DataList
                items={[
                    // Empty or 0 is what the host's system does not tell.
                    { label: t("collected:env.parentPID"), value: proc.ppid || undefined },
                    {
                        label: t("collected:facts.user"),
                        value:
                            proc.user || proc.uid
                                ? t("collected:env.userWithIDs", { user: proc.user || "—", uid: proc.uid ?? "—", gid: proc.gid ?? "—" })
                                : undefined,
                    },
                    { label: t("collected:facts.commandLine"), value: mono(proc.cmdline?.join(" ")) },
                    { label: t("collected:env.executable"), value: mono(proc.executable) },
                    { label: t("collected:env.cwd"), value: mono(proc.cwd) },
                    {
                        label: t("collected:facts.started"),
                        value: proc.started_at_unix ? new Date(proc.started_at_unix * 1000).toLocaleString(locale()) : undefined,
                    },
                ]}
            />
            <ProcessNotes proc={proc} />
            <VariablesTable vars={proc.environment} q={q} />
        </div>
    );
}


// ProcessNotes says what the collector could not read or collect in
// full for one process (#511, #521); the snapshot's notes say why.
function ProcessNotes({ proc }: { proc: HostEnvProcess }) {
    const t = useT();
    return (
        <>
            {proc.environment_error && (
                <div className="text-warning">{t("collected:env.unreadable", { error: proc.environment_error })}</div>
            )}
            {proc.cmdline_truncated && (
                <div className="text-warning">{t("collected:env.commandCut")}</div>
            )}
            {proc.environment_truncated && (
                <div className="text-warning">
                    {t(proc.omitted_variables ? "collected:env.cutOmitted" : "collected:env.cut", { count: proc.omitted_variables ?? 0 })}
                </div>
            )}
        </>
    );
}

// VariablesTable are the variables that match the search, or all of them
// where it was something else that matched.
function VariablesTable({ vars = {}, q }: { vars?: Variables; q: string }) {
    const t = useT();
    const rows = useMemo(() => {
        const all = Object.entries(vars).sort(([a], [b]) => a.localeCompare(b));
        const needle = q.trim().toLowerCase();
        const found = all.filter(([k, v]) => k.toLowerCase().includes(needle) || v.toLowerCase().includes(needle));
        return found.length > 0 ? found : all;
    }, [vars, q]);
    if (rows.length === 0) return <div className="text-text-muted">{t("collected:env.noVariables")}</div>;
    return (
        <Table containerClassName="max-h-105 overflow-auto">
            <TableHeader>
                <TableRow>
                    <TableHead>{t("collected:env.variable")}</TableHead>
                    <TableHead>{t("collected:env.value")}</TableHead>
                </TableRow>
            </TableHeader>
            <TableBody>
                {rows.map(([k, v]) => (
                    <TableRow key={k}>
                        <TableCell className="align-top">
                            <Mono>{k}</Mono>
                        </TableCell>
                        <TableCell className="whitespace-pre-wrap wrap-anywhere">
                            <Mono>{v}</Mono>
                        </TableCell>
                    </TableRow>
                ))}
            </TableBody>
        </Table>
    );
}

function SnapshotSummary({ snapshot, ...ids }: { snapshot: HostEnvSnapshot; projectID: string; hostID: string }) {
    const t = useT();
    const { data } = useInventoryStatus(ids.projectID, ids.hostID, true);
    const notGranted = data?.kinds.some((k) => k.kind === "environment" && k.missing_permissions?.length);
    return (
        <Card
            header={
                <span className="flex items-center gap-2">
                    <span>{t("collected:env.snapshot")}</span>
                    {snapshot.truncated || notGranted ? (
                        <Badge tone="warning">{t(notGranted ? "collected:env.incomplete" : "collected:env.truncated")}</Badge>
                    ) : (
                        // Not before the status can say that a permission is missing.
                        data && <Badge tone="success">{t("collected:env.complete")}</Badge>
                    )}
                </span>
            }
            actions={<CollectEnv {...ids} />}
            data-testid="env-snapshot-summary"
        >
            <DataList
                items={[
                    { label: t("collected:env.collected"), value: fromNow(new Date(snapshot.collected_at_unix * 1000)) },
                    { label: t("collected:env.unique"), value: snapshot.variable_count },
                    { label: t("collected:env.agentPID"), value: snapshot.agent_pid && <Mono>{snapshot.agent_pid}</Mono> },
                ]}
            />
            {!!snapshot.errors?.length && (
                <div className="mt-3 text-xs text-warning">{snapshot.errors.slice(0, 5).join("; ")}</div>
            )}
        </Card>
    );
}

function CollectEnv({ projectID, hostID }: { projectID: string; hostID: string }) {
    const t = useT();
    const queryClient = useQueryClient();
    return (
        <CollectNow
            projectID={projectID}
            hostID={hostID}
            read="environment"
            collect={() => refreshHostEnvironment(projectID, hostID)}
            reload={() => void queryClient.invalidateQueries({ queryKey: qk.hostEnvironment(projectID, hostID) })}
            said={() => t("collected:env.refreshed")}
        />
    );
}
