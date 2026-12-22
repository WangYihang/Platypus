import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import Card from "../../components/Card";
import EmptyState from "../../components/EmptyState";
import Mono from "../../components/Mono";
import { font, space } from "../../layout/theme";
import { EnvMatch, EnvSearchOpts, Host, envSearchParams, searchProjectEnvironment } from "../../lib/api";
import { RedactionNotice } from "../host/plugins/shared/InventoryNotice";

import {
    ExportButtons,
    FilterRow,
    HostGroupHeader,
    HostSelect,
    Note,
    SearchError,
    groupByHost,
} from "./shared";

import { Input } from "@/components/ui/input";
import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
} from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

const PAGE_LIMIT = 500;

function sourceLabel(m: EnvMatch): string {
    if (m.source === "file") return m.path ?? "";
    return `${m.process || "process"} (pid ${m.pid ?? "?"})`;
}

function EnvFilters({
    hosts,
    onApply,
}: {
    hosts: Host[];
    onApply: (o: EnvSearchOpts) => void;
}) {
    const [draft, setDraft] = useState<EnvSearchOpts>({ source: "" });
    const set = (patch: Partial<EnvSearchOpts>) => setDraft((d) => ({ ...d, ...patch }));
    return (
        <FilterRow onSubmit={() => onApply({ ...draft, limit: PAGE_LIMIT })}>
            <Input
                aria-label="Variable name"
                placeholder="Variable name"
                value={draft.name ?? ""}
                onChange={(e) => set({ name: e.target.value })}
                style={{ maxWidth: 200 }}
            />
            <Input
                aria-label="Value"
                placeholder="Value"
                value={draft.value ?? ""}
                onChange={(e) => set({ value: e.target.value })}
                style={{ maxWidth: 200 }}
            />
            <label style={{ display: "flex", gap: space[1], alignItems: "center" }}>
                <input type="checkbox" checked={!!draft.exact} onChange={(e) => set({ exact: e.target.checked })} />
                exact
            </label>
            <Select value={draft.source || "_any"} onValueChange={(v) => set({ source: v === "_any" ? "" : (v as "process" | "file") })}>
                <SelectTrigger size="sm" aria-label="Source" style={{ minWidth: 130 }}>
                    <SelectValue />
                </SelectTrigger>
                <SelectContent>
                    <SelectItem value="_any">Any source</SelectItem>
                    <SelectItem value="process">Processes</SelectItem>
                    <SelectItem value="file">Env files</SelectItem>
                </SelectContent>
            </Select>
            <HostSelect hosts={hosts} value={draft.hosts?.[0] ?? ""} onChange={(v) => set({ hosts: v ? [v] : [] })} />
        </FilterRow>
    );
}

function EnvResults({ matches, projectSlug }: { matches: EnvMatch[]; projectSlug: string }) {
    return (
        <>
            {groupByHost(matches).map((g) => (
                <div key={g.hostID}>
                    <HostGroupHeader projectSlug={projectSlug} group={g} tab="environment" />
                    <Card padding={0}>
                        <Table>
                            <TableHeader>
                                <TableRow>
                                    <TableHead className="w-[240px]">name</TableHead>
                                    <TableHead>value</TableHead>
                                    <TableHead className="w-[260px]">source</TableHead>
                                    <TableHead className="w-[100px]">user</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {g.rows.map((m, i) => (
                                    <TableRow key={`${m.source}-${m.pid ?? m.path}-${m.name}-${i}`}>
                                        <TableCell><Mono>{m.name}</Mono></TableCell>
                                        <TableCell style={{ wordBreak: "break-all" }}><Mono>{m.value}</Mono></TableCell>
                                        <TableCell style={{ fontSize: font.size.xs }}>{sourceLabel(m)}</TableCell>
                                        <TableCell style={{ fontSize: font.size.xs }}>{m.user}</TableCell>
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    </Card>
                </div>
            ))}
        </>
    );
}

export default function EnvSearchPanel({
    projectID,
    projectSlug,
    hosts,
}: {
    projectID: string;
    projectSlug: string;
    hosts: Host[];
}) {
    const [applied, setApplied] = useState<EnvSearchOpts | null>(null);
    // Searches run on submit only: each one is audited.
    const q = useQuery({
        queryKey: ["inventoryEnvSearch", projectID, applied],
        queryFn: () => searchProjectEnvironment(projectID, applied ?? {}),
        enabled: applied != null,
        retry: false,
    });
    const res = q.data;
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <div style={{ display: "flex", gap: space[3], justifyContent: "space-between", flexWrap: "wrap" }}>
                <EnvFilters hosts={hosts} onApply={setApplied} />
                <ExportButtons
                    projectID={projectID}
                    projectSlug={projectSlug}
                    kind="env"
                    params={applied ? envSearchParams(applied) : null}
                />
            </div>
            {q.error != null && <SearchError error={q.error} what="environment variables" />}
            {res && <RedactionNotice redaction={res.redaction} />}
            {res && (
                <Note>
                    {res.matches.length} match{res.matches.length === 1 ? "" : "es"} on {res.hosts_scanned} host
                    {res.hosts_scanned === 1 ? "" : "s"} with a snapshot.
                    {res.truncated && ` Showing the first ${res.limit}; narrow the search or export for more.`}
                </Note>
            )}
            {res && res.matches.length === 0 && <EmptyState title="No matching variables" />}
            {res && res.matches.length > 0 && <EnvResults matches={res.matches} projectSlug={projectSlug} />}
        </div>
    );
}
