import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Eye, FileText, Trash2 } from "lucide-react";
import { useSearchParams } from "react-router-dom";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import IconButton from "@/components/IconButton";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import {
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

const secondary = "text-text-secondary";

// ReportsTab is the reports made on a host. The one named in the URL is
// open.
export default function ReportsTab({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const client = useQueryClient();
    const [params, setParams] = useSearchParams();
    const opened = active ? params.get("report") : null;
    const [deleting, setDeleting] = useState<HostReport | null>(null);
    const page = usePagedList<HostReport, HostReportsPage>(qk.hostReports(projectID, hostID), (cursor) =>
        listHostReports(projectID, hostID, cursor),
    );
    const columns = useMemo(
        (): ServerColumn<HostReport>[] => [
            {
                id: "created",
                header: "Made",
                primary: true,
                cell: (r) => (
                    <>
                        {clockTime(r.created_at_ms)}{" "}
                        <RelativeTime value={new Date(r.created_at_ms)} className="block text-xs font-normal text-text-secondary" />
                    </>
                ),
            },
            { id: "by", header: "By", phone: "left", className: secondary, cell: (r) => r.created_by_name || "—" },
            {
                id: "contents",
                header: "Contents",
                phone: "below",
                className: `whitespace-normal ${secondary}`,
                cell: (r) => contentsOf(r),
            },
            {
                id: "size",
                header: "Size",
                phone: "right",
                className: secondary,
                cell: (r) => formatBytes(r.size_bytes),
            },
            {
                id: "actions",
                header: "Actions",
                actions: true,
                phone: "beside",
                cell: (r) => (
                    <span className="flex items-center gap-1 md:justify-end">
                        <Button size="sm" variant="outline" onClick={() => setParams({ report: r.id })}>
                            <Eye /> Open
                        </Button>
                        {r.can_delete && <IconButton label="Delete" icon={<Trash2 />} onClick={() => setDeleting(r)} />}
                    </span>
                ),
            },
        ],
        [setParams],
    );
    const days = page.first?.retention_days;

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
                refreshable
                rowID={(r) => r.id}
                empty={
                    <StateView
                        state="empty"
                        icon={<FileText />}
                        title="No reports yet"
                        description="Use Report at the top of this page to make one. It is kept here as it was."
                    />
                }
            />
            {!!days && <p className="mt-2 text-xs text-text-secondary">Reports are deleted after {days} days.</p>}
            {opened && (
                <ReportViewer key={opened} projectID={projectID} hostID={hostID} id={opened} onClose={() => setParams({})} />
            )}
            <ConfirmDialog
                open={deleting !== null}
                onOpenChange={(open) => !open && setDeleting(null)}
                title="Delete this report?"
                description="Nobody can open it afterwards. Files that were downloaded stay where they are."
                confirmLabel="Delete"
                destructive
                onConfirm={async () => {
                    if (!deleting) return;
                    await deleteHostReport(projectID, hostID, deleting.id);
                    toast.success("Report deleted");
                    void client.invalidateQueries({ queryKey: qk.hostReports(projectID, hostID) });
                }}
            />
        </>
    );
}

function contentsOf(r: HostReport): string {
    const extra = [r.commands && "commands", r.values && "environment values"].filter(Boolean).join(" and ");
    return `${r.sections.join(", ") || "No data"}${extra && `; with ${extra}`}`;
}

// ReportViewer shows the server's page of a report in a frame that runs
// nothing and has no access to this one.
function ReportViewer({ projectID, hostID, id, onClose }: { projectID: string; hostID: string; id: string; onClose: () => void }) {
    const page = useQuery({
        queryKey: qk.hostReport(projectID, hostID, id),
        queryFn: () => getHostReportPage(projectID, hostID, id),
        // It never changes, and each reading is in the activity log.
        staleTime: Infinity,
        refetchOnWindowFocus: false,
        retry: false,
    });
    const [saving, setSaving] = useState<ReportFormat | null>(null);
    async function download(format: ReportFormat) {
        setSaving(format);
        try {
            const { blob, filename } = await downloadHostReport(projectID, hostID, id, format);
            saveBlob(blob, filename);
        } catch (e) {
            toast.error(`Could not download the report: ${humanizeError(e)}`);
        } finally {
            setSaving(null);
        }
    }
    return (
        <Dialog open onOpenChange={onClose}>
            <DialogContent
                className="flex h-[calc(100vh-2rem)] flex-col sm:max-w-[min(72rem,calc(100vw-2rem))]"
                data-testid="host-report-viewer"
            >
                <DialogHeader>
                    <DialogTitle>Report</DialogTitle>
                    <DialogDescription>For a PDF, download the HTML file, open it and print it.</DialogDescription>
                </DialogHeader>
                {page.data ? (
                    <iframe title="Report" sandbox="" srcDoc={page.data} className="min-h-0 w-full flex-1 rounded-md border bg-white" />
                ) : (
                    <div className="flex-1">
                        <StateView state="loading" what="the report" error={page.error} onRetry={page.refetch} />
                    </div>
                )}
                <DialogFooter>
                    {(["json", "html"] as const).map((format) => (
                        <Button
                            key={format}
                            variant={format === "html" ? "default" : "outline"}
                            disabled={!page.data || saving !== null}
                            loading={saving === format}
                            onClick={() => void download(format)}
                        >
                            Download {format.toUpperCase()}
                        </Button>
                    ))}
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
