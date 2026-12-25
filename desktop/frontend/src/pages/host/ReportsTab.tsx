import { useCallback, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Download, Eye, FileText, Trash2 } from "lucide-react";
import { useSearchParams } from "react-router-dom";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import IconButton from "@/components/IconButton";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import {
    REPORT_FORMATS,
    type HostReport,
    type HostReportsPage,
    type ReportFormat,
    deleteHostReport,
    downloadHostReport,
    getHostReportPage,
    listHostReports,
} from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { humanizeError } from "@/lib/humanizeError";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { saveBlob } from "@/lib/saveBlob";
import { clockTime } from "@/lib/time";
import { FIXED_TABLE } from "@/lib/useTableState";

import type { PluginUIProps } from "./plugins/registry";
import { language, t, translated, useLanguage, useT } from "@/i18n";
import { personName } from "@/lib/personName";

const secondary = "text-text-secondary";

// useDownload saves a report as a file, and says which one is on its way.
function useDownload(projectID: string, hostID: string) {
    const [saving, setSaving] = useState<{ id: string; format: ReportFormat } | null>(null);
    const download = useCallback(
        async (id: string, format: ReportFormat) => {
            setSaving({ id, format });
            try {
                const { blob, filename } = await downloadHostReport(projectID, hostID, id, format, language());
                saveBlob(blob, filename);
            } catch (e) {
                toast.error(t("host:reports.downloadFailed", { error: humanizeError(e) }));
            } finally {
                setSaving(null);
            }
        },
        [projectID, hostID],
    );
    return { saving, download };
}

// ReportsTab is the reports made on a host, or the one named in the URL.
export default function ReportsTab({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const t = useT();
    const client = useQueryClient();
    const [params, setParams] = useSearchParams();
    const opened = active ? params.get("report") : null;
    const [deleting, setDeleting] = useState<HostReport | null>(null);
    const { saving, download } = useDownload(projectID, hostID);
    const page = usePagedList<HostReport, HostReportsPage>(qk.hostReports(projectID, hostID), (cursor) =>
        listHostReports(projectID, hostID, cursor),
    );
    const columns = useMemo(
        (): ServerColumn<HostReport>[] => [
            {
                id: "created",
                header: t("host:reports.made"),
                primary: true,
                cell: (r) => (
                    <>
                        {clockTime(r.created_at_ms)}{" "}
                        <RelativeTime value={new Date(r.created_at_ms)} className="block text-xs font-normal text-text-secondary" />
                    </>
                ),
            },
            { id: "by", header: t("host:reports.by"), phone: "left", className: secondary, cell: (r) => personName(t, r.created_by_name, "—") },
            {
                id: "contents",
                header: t("host:reports.contents"),
                phone: "below",
                className: `whitespace-normal ${secondary}`,
                cell: (r) => contentsOf(r),
            },
            {
                id: "size",
                header: t("host:reports.size"),
                phone: "right",
                className: secondary,
                cell: (r) => formatBytes(r.size_bytes),
            },
            {
                id: "actions",
                header: t("host:reports.actions"),
                actions: true,
                phone: "beside",
                cell: (r) => (
                    <span className="flex items-center gap-1 md:justify-end">
                        <Button size="sm" variant="outline" onClick={() => setParams({ report: r.id })}>
                            <Eye /> {t("host:reports.open")}
                        </Button>
                        <IconButton
                            label={t("host:reports.download", { format: "PDF" })}
                            icon={<Download />}
                            loading={saving?.id === r.id}
                            disabled={saving !== null}
                            onClick={() => void download(r.id, "pdf")}
                        />
                        {r.can_delete && <IconButton label={t("common:actions.delete")} icon={<Trash2 />} onClick={() => setDeleting(r)} />}
                    </span>
                ),
            },
        ],
        [download, saving, setParams, t],
    );
    const days = page.first?.retention_days;

    if (opened) {
        return <ReportViewer key={opened} projectID={projectID} hostID={hostID} id={opened} onClose={() => setParams({})} />;
    }
    return (
        <>
            <DataTable<HostReport>
                mode="server"
                id="host-reports"
                noun="report"
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                total={page.first?.total}
                rowID={(r) => r.id}
                empty={
                    <StateView
                        state="empty"
                        icon={<FileText />}
                        title={t("host:reports.none")}
                        description={t("host:reports.noneHint")}
                    />
                }
            />
            {!!days && <p className="mt-2 text-xs text-text-secondary">{t("host:reports.retention", { count: days })}</p>}
            <ConfirmDialog
                open={deleting !== null}
                onOpenChange={(open) => !open && setDeleting(null)}
                title={t("host:reports.delete.title")}
                description={t("host:reports.delete.what")}
                confirmLabel={t("common:actions.delete")}
                destructive
                onConfirm={async () => {
                    if (!deleting) return;
                    await deleteHostReport(projectID, hostID, deleting.id);
                    toast.success(t("host:reports.delete.done"));
                    void client.invalidateQueries({ queryKey: qk.hostReports(projectID, hostID) });
                }}
            />
        </>
    );
}

function contentsOf(r: HostReport): string {
    const names = r.section_ids.map((id, i) => translated("host:report.sections", id, r.sections[i] ?? id));
    const sections = names.join(t("common:comma")) || t("host:reports.noData");
    if (!r.commands && !r.values) return sections;
    const extra = r.commands && r.values ? "both" : r.commands ? "commands" : "values";
    return t(`host:reports.with.${extra}`, { sections });
}

// ReportViewer shows the server's page of a report in a frame that runs
// nothing and has no access to this one.
function ReportViewer({ projectID, hostID, id, onClose }: { projectID: string; hostID: string; id: string; onClose: () => void }) {
    const t = useT();
    const lang = useLanguage();
    const page = useQuery({
        queryKey: qk.hostReport(projectID, hostID, id, lang),
        queryFn: () => getHostReportPage(projectID, hostID, id, lang),
        // It never changes, and each reading is in the activity log.
        staleTime: Infinity,
        refetchOnWindowFocus: false,
        retry: false,
    });
    const { saving, download } = useDownload(projectID, hostID);
    return (
        <div className="flex flex-col gap-3" data-testid="host-report-viewer">
            <div className="flex flex-wrap items-center gap-2">
                <Button size="sm" variant="ghost" className="mr-auto" onClick={onClose}>
                    <ArrowLeft /> {t("host:reports.all")}
                </Button>
                {REPORT_FORMATS.map((format) => (
                    <Button
                        key={format}
                        size="sm"
                        variant={format === "pdf" ? "default" : "outline"}
                        disabled={!page.data || saving !== null}
                        loading={saving?.format === format}
                        onClick={() => void download(id, format)}
                    >
                        {t("host:reports.download", { format: format.toUpperCase() })}
                    </Button>
                ))}
            </div>
            {page.data ? (
                <iframe title={t("host:reports.report")} sandbox="" srcDoc={page.data} className="h-[75vh] w-full rounded-md border" />
            ) : (
                <StateView state="loading" what={t("host:reports.this")} error={page.error} onRetry={page.refetch} />
            )}
        </div>
    );
}
