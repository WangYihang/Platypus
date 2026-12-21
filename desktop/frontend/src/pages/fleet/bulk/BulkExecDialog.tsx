import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ChevronDown, ChevronRight, Copy } from "lucide-react";
import { toast } from "sonner";

import StatusPill from "@/components/StatusPill";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
    BULK_EXEC_DEFAULT_TIMEOUT_S,
    BULK_EXEC_MAX_TIMEOUT_S,
    type BulkExecResult,
    bulkExec,
    type Host,
    MAX_BULK_AGENTS,
} from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

import BulkTargetList from "./BulkTargetList";
import {
    classifyExecRow,
    commandFromLine,
    countExecOutcomes,
    decodeOutput,
    type ExecCounts,
    type ExecOutcome,
    hostLabel,
    targetsFromHosts,
} from "./bulkTargets";

const outcomeTone: Record<ExecOutcome, "success" | "warning" | "danger" | "neutral"> = {
    succeeded: "success",
    command_failed: "warning",
    failed: "danger",
    offline: "neutral",
};

const outcomeLabel: Record<ExecOutcome, string> = {
    succeeded: "succeeded",
    command_failed: "command failed",
    failed: "failed",
    offline: "offline",
};

// BulkExecDialog runs one command on the previewed hosts of a
// tag-filtered list (#502): command, timeout, which hosts; for more
// than one host the operator types the number of hosts to confirm.
// Then it shows each host's outcome and output.
export default function BulkExecDialog({
    projectID,
    hosts,
    selector,
    open,
    onOpenChange,
}: {
    projectID: string;
    /** The filtered hosts when the dialog opened. */
    hosts: readonly Host[];
    selector: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const qc = useQueryClient();
    const [selected, setSelected] = useState<Set<string>>(
        () => new Set(hosts.filter((h) => h.agent_id).map((h) => h.id)),
    );
    const form = useExecForm();
    const { line, shell, timeoutS, typed } = form;
    const [results, setResults] = useState<BulkExecResult[] | null>(null);

    const agentIDs = useMemo(() => targetsFromHosts(hosts.filter((h) => selected.has(h.id))), [hosts, selected]);
    const n = agentIDs.length;
    const timeout = Number(timeoutS);
    const timeoutOK = Number.isInteger(timeout) && timeout >= 1 && timeout <= BULK_EXEC_MAX_TIMEOUT_S;
    const confirmed = n <= 1 || typed.trim() === String(n);
    const tooMany = n > MAX_BULK_AGENTS;

    const run = useMutation({
        mutationFn: () => {
            const { command, args } = commandFromLine(line, shell);
            return bulkExec(projectID, {
                agent_ids: agentIDs,
                command,
                args,
                timeout_ms: timeout * 1000,
                selector: selector || undefined,
            });
        },
        onSuccess: (res) => {
            setResults(res.results);
            const c = countExecOutcomes(res.results);
            (c.succeeded === res.results.length ? toast.success : toast.warning)(`Command run: ${summarize(c)}`);
            void qc.invalidateQueries({ queryKey: qk.hosts(projectID) });
            void qc.invalidateQueries({ queryKey: qk.agentUpgradeSummary(projectID) });
        },
        onError: (e) => toast.error(`Run command: ${humanizeError(e)}`),
    });

    const canRun = !!line.trim() && n > 0 && !tooMany && timeoutOK && confirmed && !run.isPending;
    const names = useMemo(() => new Map(hosts.filter((h) => h.agent_id).map((h) => [h.agent_id as string, hostLabel(h)])), [hosts]);

    return (
        <Dialog open={open} onOpenChange={(o) => !run.isPending && onOpenChange(o)}>
            <DialogContent className="sm:max-w-3xl" data-testid="bulk-exec-dialog">
                <DialogHeader>
                    <DialogTitle>Run command on {hostsLabel(n)}</DialogTitle>
                    <DialogDescription>
                        {selector ? <>Hosts matching <span className="font-mono">{selector}</span>, as listed when this opened. </> : null}
                        The command goes to the hosts ticked below, not to whatever the tags match later.
                    </DialogDescription>
                </DialogHeader>

                {results ? (
                    <ExecResults results={results} names={names} />
                ) : (
                    <ExecForm
                        form={form}
                        hosts={hosts}
                        selected={selected}
                        onSelect={setSelected}
                        n={n}
                        timeoutOK={timeoutOK}
                        busy={run.isPending}
                    />
                )}

                <DialogFooter>
                    {results ? (
                        <Button variant="outline" onClick={() => onOpenChange(false)}>
                            Close
                        </Button>
                    ) : (
                        <>
                            <Button variant="outline" onClick={() => onOpenChange(false)} disabled={run.isPending}>
                                Cancel
                            </Button>
                            <Button
                                variant="destructive"
                                disabled={!canRun}
                                onClick={() => run.mutate()}
                                data-testid="bulk-exec-run"
                            >
                                {run.isPending ? "Running…" : `Run on ${hostsLabel(n)}`}
                            </Button>
                        </>
                    )}
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

type ExecFormState = ReturnType<typeof useExecForm>;

function useExecForm() {
    const [line, setLine] = useState("");
    const [shell, setShell] = useState(true);
    const [timeoutS, setTimeoutS] = useState(String(BULK_EXEC_DEFAULT_TIMEOUT_S));
    const [typed, setTyped] = useState("");
    return { line, setLine, shell, setShell, timeoutS, setTimeoutS, typed, setTyped };
}

// summarize lists the non-zero outcome counts, successes first.
function summarize(c: ExecCounts): string {
    const parts = [`${c.succeeded} succeeded`];
    if (c.command_failed) parts.push(`${c.command_failed} command failed`);
    if (c.failed) parts.push(`${c.failed} failed`);
    if (c.offline) parts.push(`${c.offline} offline`);
    return parts.join(", ");
}

function hostsLabel(n: number): string {
    return n === 1 ? "1 host" : `${n} hosts`;
}

// ExecForm is the command, timeout, host preview and, for more than
// one host, the typed confirmation.
function ExecForm({
    form,
    hosts,
    selected,
    onSelect,
    n,
    timeoutOK,
    busy,
}: {
    form: ExecFormState;
    hosts: readonly Host[];
    selected: ReadonlySet<string>;
    onSelect: (next: Set<string>) => void;
    n: number;
    timeoutOK: boolean;
    busy: boolean;
}) {
    return (
        <div className="flex flex-col gap-3">
            <div className="flex flex-col gap-1.5">
                <Label htmlFor="bulk-exec-command">Command</Label>
                <Input
                    id="bulk-exec-command"
                    className="font-mono"
                    placeholder={form.shell ? "uptime && df -h /" : "uptime"}
                    value={form.line}
                    onChange={(e) => form.setLine(e.target.value)}
                    disabled={busy}
                    autoFocus
                />
                <label className="flex items-center gap-2 text-xs text-text-secondary">
                    <Checkbox
                        checked={form.shell}
                        onCheckedChange={(v) => form.setShell(v === true)}
                        disabled={busy}
                        aria-label="Run through sh -c"
                    />
                    Run through <span className="font-mono">sh -c</span> (Unix hosts). Untick to run the
                    program directly, arguments split on spaces.
                </label>
            </div>
            <div className="flex items-center gap-2">
                <Label htmlFor="bulk-exec-timeout">Timeout</Label>
                <Input
                    id="bulk-exec-timeout"
                    type="number"
                    min={1}
                    max={BULK_EXEC_MAX_TIMEOUT_S}
                    className="w-24"
                    value={form.timeoutS}
                    onChange={(e) => form.setTimeoutS(e.target.value)}
                    disabled={busy}
                    aria-invalid={!timeoutOK}
                />
                <span className="text-xs text-text-secondary">
                    seconds per host (1 to {BULK_EXEC_MAX_TIMEOUT_S}). Output is kept up to 16 KiB per stream.
                </span>
            </div>
            <BulkTargetList hosts={hosts} selected={selected} onChange={onSelect} disabled={busy} />
            {n > MAX_BULK_AGENTS && (
                <p className="text-sm text-danger">
                    At most {MAX_BULK_AGENTS} hosts per run; untick {n - MAX_BULK_AGENTS}.
                </p>
            )}
            {n > 1 && (
                <div className="flex flex-col gap-1.5">
                    <Label htmlFor="bulk-exec-confirm">
                        Type <span className="font-mono">{n}</span> to confirm running this on {n} hosts
                    </Label>
                    <Input
                        id="bulk-exec-confirm"
                        className="w-32"
                        inputMode="numeric"
                        autoComplete="off"
                        value={form.typed}
                        onChange={(e) => form.setTyped(e.target.value)}
                        disabled={busy}
                    />
                </div>
            )}
        </div>
    );
}

function ExecResults({ results, names }: { results: BulkExecResult[]; names: Map<string, string> }) {
    const counts = useMemo(() => countExecOutcomes(results), [results]);
    const [open, setOpen] = useState<Set<string>>(new Set());
    const failedNames = results
        .filter((r) => classifyExecRow(r) !== "succeeded")
        .map((r) => names.get(r.agent_id) ?? r.agent_id);

    const copyFailed = async () => {
        try {
            await navigator.clipboard.writeText(failedNames.join("\n"));
            toast.success(`Copied ${failedNames.length} host name${failedNames.length === 1 ? "" : "s"}`);
        } catch (e) {
            toast.error(`Copy: ${humanizeError(e)}`);
        }
    };

    return (
        <div className="flex flex-col gap-3" data-testid="bulk-exec-results">
            <div className="flex flex-wrap items-center gap-2 text-sm" data-testid="bulk-exec-summary">
                {(Object.keys(outcomeLabel) as ExecOutcome[]).map((k) => (
                    <StatusPill key={k} tone={outcomeTone[k]}>
                        {counts[k]} {outcomeLabel[k]}
                    </StatusPill>
                ))}
                <Button
                    size="sm"
                    variant="outline"
                    className="ml-auto"
                    disabled={failedNames.length === 0}
                    onClick={() => void copyFailed()}
                >
                    <Copy className="size-3.5" />
                    Copy failed hosts
                </Button>
            </div>
            <div className="max-h-[50vh] overflow-auto rounded-md border border-border">
                <table className="w-full text-sm">
                    <thead className="sticky top-0 bg-background text-left text-xs text-text-secondary">
                        <tr>
                            <th className="w-6 px-2 py-1.5" />
                            <th className="px-2 py-1.5">Host</th>
                            <th className="px-2 py-1.5">Status</th>
                            <th className="px-2 py-1.5">Exit</th>
                            <th className="px-2 py-1.5">Detail</th>
                        </tr>
                    </thead>
                    <tbody>
                        {results.map((r) => {
                            const outcome = classifyExecRow(r);
                            const expanded = open.has(r.agent_id);
                            const hasOutput = !!(r.stdout || r.stderr);
                            const toggle = () =>
                                setOpen((prev) => {
                                    const next = new Set(prev);
                                    if (next.has(r.agent_id)) next.delete(r.agent_id);
                                    else next.add(r.agent_id);
                                    return next;
                                });
                            return (
                                <ResultRow
                                    key={r.agent_id}
                                    row={r}
                                    name={names.get(r.agent_id) ?? r.agent_id}
                                    outcome={outcome}
                                    expanded={expanded}
                                    hasOutput={hasOutput}
                                    onToggle={toggle}
                                />
                            );
                        })}
                    </tbody>
                </table>
            </div>
        </div>
    );
}

function ResultRow({
    row,
    name,
    outcome,
    expanded,
    hasOutput,
    onToggle,
}: {
    row: BulkExecResult;
    name: string;
    outcome: ExecOutcome;
    expanded: boolean;
    hasOutput: boolean;
    onToggle: () => void;
}) {
    const truncated = row.stdout_truncated || row.stderr_truncated;
    return (
        <>
            <tr data-testid={`bulk-exec-row-${row.agent_id}`} data-outcome={outcome} className="border-t border-border">
                <td className="px-2 py-1.5">
                    {hasOutput && (
                        <button
                            type="button"
                            aria-label={expanded ? `Hide output of ${name}` : `Show output of ${name}`}
                            aria-expanded={expanded}
                            onClick={onToggle}
                            className="inline-flex cursor-pointer text-text-muted"
                        >
                            {expanded ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}
                        </button>
                    )}
                </td>
                <td className="px-2 py-1.5 font-medium">{name}</td>
                <td className="px-2 py-1.5">
                    <StatusPill tone={outcomeTone[outcome]}>{outcomeLabel[outcome]}</StatusPill>
                </td>
                <td className="px-2 py-1.5 font-mono">{row.ok ? (row.exit_code ?? 0) : "—"}</td>
                <td className="px-2 py-1.5 text-xs text-text-secondary">
                    {row.error ? row.error : firstLine(decodeOutput(row.stdout))}
                    {truncated && (
                        <Badge variant="outline" className="ml-2">
                            truncated
                        </Badge>
                    )}
                </td>
            </tr>
            {expanded && (
                <tr>
                    <td />
                    <td colSpan={4} className="px-2 pb-2">
                        <Output label="stdout" b64={row.stdout} truncated={row.stdout_truncated} bytes={row.stdout_bytes} />
                        <Output label="stderr" b64={row.stderr} truncated={row.stderr_truncated} bytes={row.stderr_bytes} />
                    </td>
                </tr>
            )}
        </>
    );
}

function Output({ label, b64, truncated, bytes }: { label: string; b64?: string; truncated?: boolean; bytes?: number }) {
    if (!b64) return null;
    const text = decodeOutput(b64);
    return (
        <div className="mt-1">
            <div className="text-xs text-text-muted">
                {label}
                {truncated && bytes ? ` (first 16 KiB of ${bytes} bytes)` : ""}
            </div>
            <pre className="max-h-60 overflow-auto rounded bg-muted p-2 font-mono text-xs whitespace-pre-wrap break-all">
                {text}
            </pre>
        </div>
    );
}

function firstLine(s: string): string {
    const line = s.split("\n", 1)[0] ?? "";
    return line.length > 80 ? `${line.slice(0, 80)}…` : line;
}
