import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { DatabaseBackup, Pencil, Trash2 } from "lucide-react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import Disclosure from "@/components/Disclosure";
import HostLink from "@/components/HostLink";
import LoadMoreButton from "@/components/LoadMoreButton";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { Button } from "@/components/ui/button";
import { useT, word } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type BackupCheckHost, type BackupCheckView, deleteBackupCheck, listBackupCheckHosts, listBackupChecks } from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";

import NotUpdated from "../NotUpdated";
import BackupCheckDialog, { AddCheckButton } from "./BackupCheckDialog";
import { BackupFacts, BackupSummary, StateBadge } from "./BackupResult";
import { ORDER, reloadBackups, target } from "./backupText";

const worst = (c: BackupCheckView) => ORDER.findIndex((s) => c.states[s]);

// BackupsPage is which backups the project expects, and on how many hosts they
// are there (#585).
export default function BackupsPage() {
    const t = useT();
    const project = useCurrentProject();
    const queryKey = qk.backupChecks(project.id);
    const { data, error, refetch } = useQuery({ queryKey, queryFn: () => listBackupChecks(project.id) });
    const [open, setOpen] = useState<{ what: "change" | "delete"; check: BackupCheckView } | null>(null);
    if (!data) return <StateView state="loading" error={error} onRetry={refetch} />;
    const { checks, max_checks: max, can_edit: canEdit } = data;
    if (checks.length === 0) {
        return (
            <PageBody>
                <StateView
                    state="empty"
                    icon={<DatabaseBackup />}
                    title={t("backups:empty.title")}
                    description={
                        <>
                            {t("backups:empty.why")} {t("backups:notRestored")} {!canEdit && t("backups:empty.mayNot")}
                        </>
                    }
                    action={canEdit && <AddCheckButton projectID={project.id} />}
                />
            </PageBody>
        );
    }
    return (
        <PageBody>
            <NotUpdated kinds={["backups"]} />
            <Toolbar
                count={canEdit && checks.length >= max && t("backups:full", { max })}
                actions={canEdit && <AddCheckButton projectID={project.id} disabled={checks.length >= max} />}
            >
                <p className="text-sm text-text-secondary">{t("backups:notRestored")}</p>
            </Toolbar>
            <div className="grid grid-cols-[minmax(0,1fr)] gap-2" data-testid="backup-checks">
                {checks
                    .toSorted((a, b) => worst(a) - worst(b))
                    .map((c) => (
                        <Disclosure key={c.id} summary={<Summary check={c} />}>
                            <BackupFacts check={c} scope={<Scope check={c} />} />
                            {canEdit && (
                                <div className="flex flex-wrap gap-2">
                                    <Button size="sm" variant="outline" onClick={() => setOpen({ what: "change", check: c })}>
                                        <Pencil />
                                        {t("backups:change")}
                                    </Button>
                                    <Button size="sm" variant="outline" onClick={() => setOpen({ what: "delete", check: c })}>
                                        <Trash2 />
                                        {t("backups:delete")}
                                    </Button>
                                </div>
                            )}
                            <Hosts projectID={project.id} slug={project.slug} check={c} />
                        </Disclosure>
                    ))}
            </div>
            {open?.what === "change" && <BackupCheckDialog projectID={project.id} check={open.check} close={() => setOpen(null)} />}
            {open?.what === "delete" && <DeleteDialog projectID={project.id} check={open.check} close={() => setOpen(null)} />}
        </PageBody>
    );
}

function Scope({ check }: { check: BackupCheckView }) {
    const t = useT();
    return check.tag ? t("backups:scope.tag", { tag: check.tag, count: check.hosts }) : t("backups:scope.all", { count: check.hosts });
}

function Summary({ check: c }: { check: BackupCheckView }) {
    const t = useT();
    return (
        <>
            <span className="min-w-0 flex-1 basis-60">
                <span className="block font-medium wrap-anywhere">{c.name}</span>
                <span className="block font-mono text-xs text-text-secondary wrap-anywhere">{target(c)}</span>
            </span>
            {ORDER.map((state) => {
                const count = c.states[state];
                return (
                    !!count && (
                        <StateBadge key={state} state={state}>
                            {t("backups:count", { state: word("backups:state", state), count })}
                        </StateBadge>
                    )
                );
            })}
            {c.hosts === 0 && <span className="text-text-secondary">{t("backups:noHosts")}</span>}
        </>
    );
}

function Hosts({ projectID, slug, check }: { projectID: string; slug: string; check: BackupCheckView }) {
    const t = useT();
    const { items, error, refetch, hasMore, loadMore, loadingMore } = usePagedList<BackupCheckHost>(
        [...qk.backupChecks(projectID), check.id, "hosts"],
        (cursor) => listBackupCheckHosts(projectID, check.id, cursor),
    );
    if (!items) return <StateView state="loading" error={error} onRetry={refetch} />;
    return (
        <section aria-label={t("backups:fact.hosts")}>
            <ul className="grid divide-y divide-border">
                {items.map((h) => (
                    <li key={h.host_id} className="flex flex-wrap items-center gap-2 py-1.5">
                        <BackupSummary backup={h} unit={!!check.unit}>
                            <HostLink project={slug} id={h.host_id} name={h.hostname} view="backups" />
                        </BackupSummary>
                    </li>
                ))}
            </ul>
            {hasMore && <LoadMoreButton loading={loadingMore} onClick={loadMore} label={t("backups:more")} />}
        </section>
    );
}

function DeleteDialog({ projectID, check, close }: { projectID: string; check: BackupCheckView; close: () => void }) {
    const t = useT();
    const queryClient = useQueryClient();
    const confirm = async () => {
        await deleteBackupCheck(projectID, check.id);
        toast.success(t("backups:deleted"));
        reloadBackups(queryClient, projectID, true);
    };
    return (
        <ConfirmDialog
            open
            onOpenChange={(open) => !open && close()}
            title={t("backups:deleteTitle", { name: check.name })}
            description={t("backups:deleteWhat")}
            confirmLabel={t("backups:delete")}
            destructive
            onConfirm={confirm}
        />
    );
}
