// Environment tab — shows the snapshot collected by sys-env-linux:
// every readable process's environment plus the variables parsed from
// system / per-user environment and shell startup files.
//
// Data comes from the server-side persisted snapshot, so it renders even
// while the agent is offline. "Collect now" triggers a fresh collection
// over the live agent link (inventory:refresh permission). The server
// masks values the caller may not see (inventory:secrets) or that the
// host's inventory policy redacts; RedactionNotice explains which.

import { useDeferredValue, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from "@/components/ui/table";

import Card from "../../../../components/Card";
import DataList from "../../../../components/DataList";
import EmptyState from "../../../../components/EmptyState";
import Mono from "../../../../components/Mono";
import RefreshButton from "../../../../components/RefreshButton";
import StatusPill from "../../../../components/StatusPill";
import { font, palette, radius, space } from "../../../../layout/theme";
import {
    HostEnvFile,
    HostEnvProcess,
    HostEnvSnapshot,
    getHostEnvironment,
    refreshHostEnvironment,
} from "../../../../lib/api";
import { deniedPermission } from "../../../../lib/deniedPermission";
import { humanizeError } from "../../../../lib/humanizeError";
import { qk } from "../../../../lib/queryKeys";
import { fromNow } from "../../../../lib/time";

import type { PluginUIProps } from "../registry";
import { useHostContext } from "../../HostContext";
import CollectionStatus from "../shared/CollectionStatus";
import { InventoryAccessDenied, RedactionNotice } from "../shared/InventoryNotice";

function formatUnix(unix?: number): string {
    if (!unix) return "—";
    return new Date(unix * 1000).toLocaleString();
}

function processSearchText(p: HostEnvProcess): string {
    const parts: string[] = [
        String(p.pid),
        p.name ?? "",
        p.user ?? "",
        p.executable ?? "",
        p.cwd ?? "",
        (p.cmdline ?? []).join(" "),
    ];
    for (const [k, v] of Object.entries(p.environment ?? {})) {
        parts.push(k, v);
    }
    return parts.join("\n").toLowerCase();
}

function fileSearchText(f: HostEnvFile): string {
    const parts: string[] = [f.path, f.kind ?? "", f.user ?? ""];
    for (const [k, v] of Object.entries(f.variables ?? {})) {
        parts.push(k, v);
    }
    return parts.join("\n").toLowerCase();
}

function matchesQuery(haystack: string, query: string): boolean {
    return query === "" || haystack.includes(query);
}

function filteredVariables(
    vars: Record<string, string> | undefined,
    query: string,
): Array<[string, string]> {
    return Object.entries(vars ?? {})
        .filter(([k, v]) =>
            query === "" ||
            k.toLowerCase().includes(query) ||
            v.toLowerCase().includes(query),
        )
        .sort(([a], [b]) => a.localeCompare(b));
}

function VariablesTable({
    vars,
    query,
}: {
    vars?: Record<string, string>;
    query: string;
}) {
    const rows = filteredVariables(vars, query);
    if (rows.length === 0) {
        return (
            <div style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                {query ? "No variables match the search." : "No variables recorded."}
            </div>
        );
    }
    return (
        <div style={{ maxHeight: 420, overflow: "auto" }}>
            <Table>
                <TableHeader>
                    <TableRow>
                        <TableHead className="w-[240px]">variable</TableHead>
                        <TableHead>value</TableHead>
                    </TableRow>
                </TableHeader>
                <TableBody>
                    {rows.map(([k, v]) => (
                        <TableRow key={k}>
                            <TableCell>
                                <Mono>{k}</Mono>
                            </TableCell>
                            <TableCell
                                style={{
                                    whiteSpace: "pre-wrap",
                                    wordBreak: "break-all",
                                }}
                            >
                                <Mono>{v}</Mono>
                            </TableCell>
                        </TableRow>
                    ))}
                </TableBody>
            </Table>
        </div>
    );
}

const noteStyle = { marginTop: space[3], color: palette.warning, fontSize: font.size.xs };

// ProcessNotes says what the collector could not read or collect in
// full for one process (#511, #521); the snapshot's notes say why.
function ProcessNotes({ proc }: { proc: HostEnvProcess }) {
    const omitted = proc.omitted_variables ? ` (${proc.omitted_variables} variables omitted)` : "";
    return (
        <>
            {proc.environment_error && (
                <div style={noteStyle}>Environment unreadable: {proc.environment_error}</div>
            )}
            {proc.cmdline_truncated && (
                <div style={noteStyle}>Command line not collected in full.</div>
            )}
            {proc.environment_truncated && (
                <div style={noteStyle}>
                    Environment not collected in full{omitted}.
                </div>
            )}
        </>
    );
}

function ProcessDetail({
    proc,
    query,
}: {
    proc: HostEnvProcess | null;
    query: string;
}) {
    if (!proc) {
        return (
            <Card header="Process" padding={5} data-testid="env-process-detail">
                <span style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                    No process selected.
                </span>
            </Card>
        );
    }
    const envCount = Object.keys(proc.environment ?? {}).length;
    return (
        <Card
            header={
                <span style={{ display: "flex", alignItems: "center", gap: space[2] }}>
                    <span>Process {proc.pid}</span>
                    {proc.name ? <Mono>{proc.name}</Mono> : null}
                    <StatusPill tone="neutral">{envCount} vars</StatusPill>
                </span>
            }
            padding={5}
            data-testid="env-process-detail"
        >
            <DataList
                columnLabelWidth={110}
                items={[
                    { label: "pid / ppid", value: `${proc.pid} / ${proc.ppid ?? "—"}` },
                    {
                        label: "user",
                        value: `${proc.user || "—"} (uid ${proc.uid ?? "—"}, gid ${proc.gid ?? "—"})`,
                    },
                    {
                        label: "cmdline",
                        value: proc.cmdline?.length ? (
                            <Mono>{proc.cmdline.join(" ")}</Mono>
                        ) : (
                            "—"
                        ),
                    },
                    {
                        label: "executable",
                        value: proc.executable ? <Mono>{proc.executable}</Mono> : "—",
                    },
                    {
                        label: "cwd",
                        value: proc.cwd ? <Mono>{proc.cwd}</Mono> : "—",
                    },
                    {
                        label: "started",
                        value: formatUnix(proc.started_at_unix),
                    },
                ]}
            />
            <ProcessNotes proc={proc} />
            <div style={{ marginTop: space[3] }}>
                <VariablesTable vars={proc.environment} query={query} />
            </div>
        </Card>
    );
}

function ProcessesPane({
    processes,
    query,
}: {
    processes: HostEnvProcess[];
    query: string;
}) {
    const [selectedPID, setSelectedPID] = useState<number | null>(null);
    const selected =
        processes.find((p) => p.pid === selectedPID) ?? processes[0] ?? null;
    return (
        <div
            style={{
                display: "grid",
                gridTemplateColumns: "minmax(260px, 360px) minmax(0, 1fr)",
                gap: space[3],
                alignItems: "start",
            }}
        >
            <Card
                header={`Processes (${processes.length})`}
                padding={0}
                data-testid="env-process-list"
                style={{ maxHeight: 620, overflow: "auto" }}
            >
                {processes.length === 0 ? (
                    <div style={{ padding: space[4], color: palette.textMuted, fontSize: font.size.xs }}>
                        No processes match the search.
                    </div>
                ) : (
                    processes.map((p) => {
                        const active = selected?.pid === p.pid;
                        const envCount = Object.keys(p.environment ?? {}).length;
                        return (
                            <button
                                key={p.pid}
                                type="button"
                                onClick={() => setSelectedPID(p.pid)}
                                style={{
                                    display: "block",
                                    width: "100%",
                                    textAlign: "left",
                                    padding: `${space[3]} ${space[4]}`,
                                    background: active
                                        ? palette.surfaceHover
                                        : "transparent",
                                    border: "none",
                                    borderBottom: `1px solid ${palette.border}`,
                                    color: palette.textPrimary,
                                    cursor: "pointer",
                                }}
                            >
                                <div style={{ display: "flex", gap: space[2], alignItems: "baseline" }}>
                                    <Mono>{p.pid}</Mono>
                                    <span style={{ fontWeight: 600, fontSize: font.size.sm }}>
                                        {p.name || "(unnamed)"}
                                    </span>
                                    <span style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                                        {p.user || "—"} · {envCount} vars
                                    </span>
                                </div>
                                <div
                                    style={{
                                        marginTop: 2,
                                        color: palette.textSecondary,
                                        fontFamily: font.mono,
                                        fontSize: font.size.xs,
                                        overflow: "hidden",
                                        textOverflow: "ellipsis",
                                        whiteSpace: "nowrap",
                                    }}
                                >
                                    {(p.cmdline ?? []).join(" ") || p.executable || "—"}
                                </div>
                            </button>
                        );
                    })
                )}
            </Card>
            <ProcessDetail proc={selected} query={query} />
        </div>
    );
}

function FileDetail({
    file,
    query,
}: {
    file: HostEnvFile | null;
    query: string;
}) {
    if (!file) {
        return (
            <Card header="File" padding={5} data-testid="env-file-detail">
                <span style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                    No file selected.
                </span>
            </Card>
        );
    }
    const count = Object.keys(file.variables ?? {}).length;
    return (
        <Card
            header={
                <span style={{ display: "flex", alignItems: "center", gap: space[2] }}>
                    <Mono>{file.path}</Mono>
                    <StatusPill tone="neutral">{count} vars</StatusPill>
                </span>
            }
            padding={5}
            data-testid="env-file-detail"
        >
            <DataList
                columnLabelWidth={110}
                items={[
                    { label: "kind", value: file.kind || "—" },
                    { label: "user", value: file.user || "—" },
                ]}
            />
            {file.truncated && (
                <div style={{ marginTop: space[3], color: palette.warning, fontSize: font.size.xs }}>
                    Parsed variables truncated to fit the collection page
                    {file.omitted_variables
                        ? ` (${file.omitted_variables} variables omitted)`
                        : ""}
                    .
                </div>
            )}
            <div style={{ marginTop: space[3] }}>
                <VariablesTable vars={file.variables} query={query} />
            </div>
        </Card>
    );
}

function FilesPane({
    files,
    query,
}: {
    files: HostEnvFile[];
    query: string;
}) {
    const [selectedPath, setSelectedPath] = useState<string | null>(null);
    const selected =
        files.find((f) => f.path === selectedPath) ?? files[0] ?? null;
    return (
        <div
            style={{
                display: "grid",
                gridTemplateColumns: "minmax(260px, 360px) minmax(0, 1fr)",
                gap: space[3],
                alignItems: "start",
            }}
        >
            <Card
                header={`Environment files (${files.length})`}
                padding={0}
                data-testid="env-file-list"
                style={{ maxHeight: 620, overflow: "auto" }}
            >
                {files.length === 0 ? (
                    <div style={{ padding: space[4], color: palette.textMuted, fontSize: font.size.xs }}>
                        No environment files match the search.
                    </div>
                ) : (
                    files.map((f) => {
                        const active = selected?.path === f.path;
                        const count = Object.keys(f.variables ?? {}).length;
                        return (
                            <button
                                key={f.path}
                                type="button"
                                onClick={() => setSelectedPath(f.path)}
                                style={{
                                    display: "block",
                                    width: "100%",
                                    textAlign: "left",
                                    padding: `${space[3]} ${space[4]}`,
                                    background: active
                                        ? palette.surfaceHover
                                        : "transparent",
                                    border: "none",
                                    borderBottom: `1px solid ${palette.border}`,
                                    color: palette.textPrimary,
                                    cursor: "pointer",
                                }}
                            >
                                <div
                                    style={{
                                        fontFamily: font.mono,
                                        fontSize: font.size.xs,
                                        overflow: "hidden",
                                        textOverflow: "ellipsis",
                                        whiteSpace: "nowrap",
                                    }}
                                >
                                    {f.path}
                                </div>
                                <div style={{ color: palette.textMuted, fontSize: font.size.xs }}>
                                    {f.kind || "file"}
                                    {f.user ? ` · ${f.user}` : ""} · {count} vars
                                </div>
                            </button>
                        );
                    })
                )}
            </Card>
            <FileDetail file={selected} query={query} />
        </div>
    );
}

function SnapshotSummary({
    snapshot,
    onRefresh,
    refreshing,
}: {
    snapshot: HostEnvSnapshot;
    onRefresh: () => void;
    refreshing: boolean;
}) {
    return (
        <Card
            header={
                <span
                    style={{
                        display: "flex",
                        alignItems: "center",
                        justifyContent: "space-between",
                        gap: space[2],
                        width: "100%",
                    }}
                >
                    <span style={{ display: "flex", alignItems: "center", gap: space[2] }}>
                        <span>Environment snapshot</span>
                        {snapshot.truncated ? (
                            <StatusPill tone="warning">truncated</StatusPill>
                        ) : (
                            <StatusPill tone="success">complete</StatusPill>
                        )}
                    </span>
                    <RefreshButton
                        loading={refreshing}
                        onClick={onRefresh}
                        label="Collect now"
                    />
                </span>
            }
            padding={5}
            data-testid="env-snapshot-summary"
        >
            <DataList
                columnLabelWidth={150}
                items={[
                    {
                        label: "collected",
                        value: fromNow(
                            new Date(snapshot.collected_at_unix * 1000).toISOString(),
                        ),
                    },
                    {
                        label: "processes / files",
                        value: `${snapshot.process_count ?? snapshot.processes?.length ?? 0} processes · ${snapshot.file_count ?? snapshot.files?.length ?? 0} files`,
                    },
                    {
                        label: "unique variables",
                        value: String(snapshot.variable_count ?? "—"),
                    },
                    {
                        label: "agent pid",
                        value: snapshot.agent_pid ? <Mono>{snapshot.agent_pid}</Mono> : "—",
                    },
                ]}
            />
            {snapshot.errors && snapshot.errors.length > 0 && (
                <div style={{ marginTop: space[3], color: palette.warning, fontSize: font.size.xs }}>
                    {snapshot.errors.slice(0, 5).join("; ")}
                </div>
            )}
        </Card>
    );
}

function snapshotListCount(declared: number | undefined, items?: unknown[]): number {
    return declared ?? items?.length ?? 0;
}

function useEnvSnapshot(projectID: string, hostID: string, active: boolean, query: string) {
    const queryClient = useQueryClient();
    const envQuery = useQuery({
        queryKey: qk.hostEnvironment(projectID, hostID),
        queryFn: () => getHostEnvironment(projectID, hostID),
        enabled: active,
        refetchOnWindowFocus: false,
    });
    const refresh = useMutation({
        mutationFn: () => refreshHostEnvironment(projectID, hostID),
        onSuccess: (fresh) => {
            queryClient.setQueryData(qk.hostEnvironment(projectID, hostID), fresh);
            toast.success("Environment refreshed");
        },
        onError: (e) => toast.error(humanizeError(e)),
        onSettled: () =>
            void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(projectID, hostID) }),
    });
    const snapshot = envQuery.data?.snapshot ?? null;
    const processes = useMemo(
        () =>
            (snapshot?.processes ?? []).filter((p) =>
                matchesQuery(processSearchText(p), query),
            ),
        [snapshot?.processes, query],
    );
    const files = useMemo(
        () =>
            (snapshot?.files ?? []).filter((f) =>
                matchesQuery(fileSearchText(f), query),
            ),
        [snapshot?.files, query],
    );
    return {
        snapshot,
        redaction: envQuery.data?.redaction,
        maskedValues: envQuery.data?.masked_values,
        policyMode: envQuery.data?.policy_mode,
        isLoading: envQuery.isLoading,
        error: envQuery.error,
        isFetching: envQuery.isFetching,
        refresh,
        processes,
        files,
    };
}

function EnvActivityEmpty({ onRefresh, pending }: { onRefresh: () => void; pending: boolean }) {
    return (
        <EmptyState
            icon={<KeyRound />}
            title="No environment snapshot yet"
            description="The environment is collected automatically when the agent connects. You can also trigger a collection now."
            action={
                <Button type="button" size="sm" onClick={onRefresh} disabled={pending}>
                    {pending ? "Collecting…" : "Collect now"}
                </Button>
            }
        />
    );
}

export default function EnvActivity({ projectID, active }: PluginUIProps) {
    const { hostID } = useHostContext();
    const [search, setSearch] = useState("");
    const [mode, setMode] = useState<"processes" | "files">("processes");
    const query = useDeferredValue(search.trim().toLowerCase());
    const data = useEnvSnapshot(projectID, hostID, active, query);
    const snapshot = data.snapshot;

    if (data.isLoading) {
        return (
            <div style={{ color: palette.textSecondary, fontSize: font.size.sm }}>
                Loading environment snapshot…
            </div>
        );
    }
    const denied = deniedPermission(data.error);
    if (denied) {
        return <InventoryAccessDenied what="environment" permission={denied} />;
    }
    if (data.error) {
        return (
            <div style={{ color: palette.danger, fontSize: font.size.sm }}>
                {humanizeError(data.error)}
            </div>
        );
    }
    if (!snapshot) {
        return (
            <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
                <CollectionStatus
                    projectID={projectID}
                    hostID={hostID}
                    kind="environment"
                    active={active}
                />
                <EnvActivityEmpty
                    onRefresh={() => data.refresh.mutate()}
                    pending={data.refresh.isPending}
                />
            </div>
        );
    }

    const processCount = snapshotListCount(snapshot.process_count, snapshot.processes);
    const fileCount = snapshotListCount(snapshot.file_count, snapshot.files);
    return (
        <div
            style={{
                display: "flex",
                flexDirection: "column",
                gap: space[3],
                maxWidth: 1200,
            }}
        >
            <SnapshotSummary
                snapshot={snapshot}
                onRefresh={() => data.refresh.mutate()}
                refreshing={data.refresh.isPending || data.isFetching}
            />
            <CollectionStatus projectID={projectID} hostID={hostID} kind="environment" active={active} />
            <RedactionNotice
                redaction={data.redaction}
                policyMode={data.policyMode}
                masked={data.maskedValues}
            />
            <div
                style={{
                    display: "flex",
                    flexWrap: "wrap",
                    alignItems: "center",
                    gap: space[2],
                }}
            >
                <input
                    type="search"
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder="Search processes, files, variable names or values…"
                    aria-label="Search environment"
                    style={{
                        flex: "1 1 260px",
                        minWidth: 220,
                        padding: "6px 10px",
                        background: palette.surface,
                        color: palette.textPrimary,
                        border: `1px solid ${palette.border}`,
                        borderRadius: radius.md,
                        fontSize: font.size.sm,
                    }}
                />
                <div style={{ display: "flex", gap: space[1] }}>
                    <Button
                        type="button"
                        size="sm"
                        variant={mode === "processes" ? "default" : "outline"}
                        aria-pressed={mode === "processes"}
                        onClick={() => setMode("processes")}
                    >
                        Processes ({processCount})
                    </Button>
                    <Button
                        type="button"
                        size="sm"
                        variant={mode === "files" ? "default" : "outline"}
                        aria-pressed={mode === "files"}
                        onClick={() => setMode("files")}
                    >
                        Files ({fileCount})
                    </Button>
                </div>
            </div>
            {mode === "processes" ? (
                <ProcessesPane processes={data.processes} query={query} />
            ) : (
                <FilesPane files={data.files} query={query} />
            )}
        </div>
    );
}
