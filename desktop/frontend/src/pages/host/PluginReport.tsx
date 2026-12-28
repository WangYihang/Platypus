import { useQuery } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { type T, locale, useLanguage, useT, word } from "@/i18n";
import type { Tone } from "@/layout/theme";
import { getPluginReport } from "@/lib/api/agents/plugins";
import { cn } from "@/lib/cn";
import { formatBytes } from "@/lib/format";
import { usePluginReports } from "@/lib/installedPlugins";
import { formatSeconds } from "@/lib/time";

import { useWhyNot } from "./HostContext";
import { pluginLanguage, pluginName } from "@/lib/pluginName";

type Row = Record<string, unknown>;

const LEVELS: Record<string, Tone> = { ok: "success", warning: "warning", critical: "danger" };
const NAMES = ["name", "names"];
const MAX_ROWS = 1000;

const isRow = (v: unknown): v is Row => typeof v === "object" && v !== null && !Array.isArray(v);
const isEmpty = (v: unknown) => v === null || v === undefined || v === "" || (Array.isArray(v) && v.length === 0);

/** A path wraps anywhere, so that dates and numbers beside it need not. */
const isText = (v: unknown) => !isEmpty(v) && typeof v !== "number";

type Labels = Map<string, string>;
const MAX_LABEL = 60;

/** The headings that the plugin has for its own keys: one short line of text each. */
function labelsOf(v: unknown): Labels {
    return new Map(Object.entries(isRow(v) ? v : {}).flatMap(([key, label]) => {
        const text = typeof label === "string" ? label.replace(/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/gu, " ").trim() : "";
        return text ? [[key, Array.from(text).slice(0, MAX_LABEL).join("")] as const] : [];
    }));
}

/** errors_percent reads "Errors percent" where there is no word for it. */
const nameOf = (key: string, labels: Labels) => labels.get(key) ?? word("pluginReport:key", key, key.charAt(0).toUpperCase() + key.slice(1).replaceAll("_", " "));

// PluginReport shows what a plugin that is not built in found. It knows
// nothing of the plugin: docs/design/optional-plugin-pages.md.
export default function PluginReport({ projectID, agentID, pluginID }: { projectID: string; agentID: string; pluginID: string }) {
    const t = useT();
    const plugins = usePluginReports(projectID, agentID);
    const seesAll = !useWhyNot("plugins:read");
    useLanguage();
    const lang = pluginLanguage();
    const report = useQuery({
        queryKey: ["plugin-report", projectID, agentID, pluginID, lang],
        queryFn: () => getPluginReport(projectID, agentID, pluginID, lang),
        retry: false,
        refetchOnWindowFocus: false,
    });
    const known = plugins.data?.find((p) => p.id === pluginID);
    const plugin = known ? pluginName(known) : pluginID;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-6">
            <div className="grid gap-1">
                {seesAll && (
                    <Link to="?" className="flex w-fit items-center gap-1.5 text-sm text-text-secondary hover:text-text-primary">
                        <ArrowLeft className="size-3.5" />
                        {t("pluginReport:back")}
                    </Link>
                )}
                <div className="flex flex-wrap items-center justify-between gap-3">
                    <h2 className="text-lg font-semibold">{t("pluginReport:title", { plugin })}</h2>
                    <Button size="sm" variant="outline" loading={report.isFetching} onClick={() => void report.refetch()}>
                        {t("pluginReport:again")}
                    </Button>
                </div>
                <p className="text-sm text-text-secondary">{report.isPending ? t("pluginReport:asking") : t("pluginReport:about")}</p>
            </div>
            {report.data === undefined ? (
                <StateView state="loading" what={t("pluginReport:title", { plugin })} error={report.error} onRetry={report.refetch} />
            ) : (
                <Answer answer={isRow(report.data) ? report.data : { report: report.data }} />
            )}
        </div>
    );
}

function Answer({ answer: { _labels, ...answer } }: { answer: Row }) {
    const t = useT();
    const labels = labelsOf(_labels);
    const entries = Object.entries(answer);
    const tables = entries.flatMap(([key, v]) => (Array.isArray(v) && v.every(isRow) ? [{ key, rows: v }] : []));
    const facts = entries.filter(([key]) => !tables.some((table) => table.key === key));
    return (
        <>
            {facts.length > 0 && <DataList items={facts.map(([key, v]) => ({ label: nameOf(key, labels), value: shown(t, key, v) }))} />}
            {tables.map(({ key, rows }) => (
                <section key={key} className="grid grid-cols-[minmax(0,1fr)] gap-2">
                    <h3 className="text-sm font-semibold">{nameOf(key, labels)}</h3>
                    {rows.length > 0 ? <Rows rows={rows} labels={labels} /> : <p className="text-sm text-text-secondary">{t("pluginReport:nothing")}</p>}
                </section>
            ))}
        </>
    );
}

function Rows({ rows, labels }: { rows: Row[]; labels: Labels }) {
    const t = useT();
    // A column that is empty in every row says nothing.
    const columns = [...new Set(rows.flatMap((r) => Object.keys(r)))].filter((c) => rows.some((r) => !isEmpty(r[c])));
    return (
        <>
            <Table containerClassName="rounded-md border border-border">
                <TableHeader>
                    <TableRow>
                        {columns.map((c) => (
                            <TableHead key={c}>{nameOf(c, labels)}</TableHead>
                        ))}
                    </TableRow>
                </TableHeader>
                <TableBody>
                    {rows.slice(0, MAX_ROWS).map((row, i) => (
                        <TableRow key={i}>
                            {columns.map((c) => (
                                <TableCell key={c} className={cn("max-w-120 align-top", isText(row[c]) && "min-w-28 wrap-anywhere whitespace-normal")}>
                                    {shown(t, c, row[c])}
                                </TableCell>
                            ))}
                        </TableRow>
                    ))}
                </TableBody>
            </Table>
            {rows.length > MAX_ROWS && <p className="text-xs text-text-muted">{t("pluginReport:more", { count: rows.length - MAX_ROWS })}</p>}
        </>
    );
}

function moment(unix: number): ReactNode {
    if (unix <= 0) return "—";
    const at = new Date(unix * 1000);
    return (
        <>
            {at.toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" })}
            <div className="text-xs text-text-muted">
                <RelativeTime value={at} />
            </div>
        </>
    );
}

/** A value as text; the end of its name says what it is. */
function shown(t: T, key: string, v: unknown): ReactNode {
    if (isEmpty(v)) return "—";
    if (typeof v === "boolean") return t(v ? "pluginReport:yes" : "pluginReport:no");
    if (typeof v === "number") {
        if (key.endsWith("_unix")) return moment(v);
        if (key.endsWith("_bytes")) return formatBytes(v);
        if (key.endsWith("_seconds")) return formatSeconds(v);
        return key.endsWith("_percent") ? `${v} %` : v.toLocaleString();
    }
    if (typeof v === "string") {
        // A name is no code: a database may be called "missing".
        const text = NAMES.includes(key) ? v : word("pluginReport:value", v);
        const tone = key === "level" && LEVELS[v];
        return tone ? <Badge tone={tone} dot className="text-sm font-normal">{text}</Badge> : text;
    }
    if (Array.isArray(v) && !v.some(isRow)) return v.map((item, i) => <div key={i}>{shown(t, key, item)}</div>);
    return <code className="text-xs">{JSON.stringify(v)}</code>;
}
