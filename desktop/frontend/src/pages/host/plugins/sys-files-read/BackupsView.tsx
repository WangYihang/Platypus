import { useQuery, useQueryClient } from "@tanstack/react-query";
import { DatabaseBackup } from "lucide-react";
import { Link } from "react-router-dom";

import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import LoadMoreButton from "@/components/LoadMoreButton";
import StateView from "@/components/StateView";
import Toolbar from "@/components/Toolbar";
import { useT } from "@/i18n";
import { projectHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type BackupCheck, type BackupFile, type HostBackups, getHostBackups, listBackupFiles, refreshHostBackups } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { AddCheckButton } from "@/pages/inventory/backups/BackupCheckDialog";
import { BackupFacts, BackupSummary, at } from "@/pages/inventory/backups/BackupResult";
import { ORDER, reloadBackups } from "@/pages/inventory/backups/backupText";

import type { PluginUIProps } from "../registry";
import CollectNow from "../shared/CollectNow";
import CollectionStatus from "../shared/CollectionStatus";

const place = (b: HostBackups["backups"][number]) => ORDER.indexOf(b.state ?? "none");

// BackupsView is how the project's backup checks went on the host (#585).
export default function BackupsView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const queryClient = useQueryClient();
    const { slug } = useCurrentProject();
    const access = useAccess(projectID);
    const { data, error, refetch } = useQuery({ queryKey: qk.hostBackups(projectID, hostID), queryFn: () => getHostBackups(projectID, hostID), enabled: active });
    if (!data) return <StateView state="loading" error={error} onRetry={refetch} />;
    const all = (
        <Link to={projectHref(slug, "inventory/backups")} className="underline underline-offset-2">
            {t("backups:host.all")}
        </Link>
    );
    if (data.backups.length === 0) {
        return (
            <StateView
                state="empty"
                icon={<DatabaseBackup />}
                title={t("backups:host.none")}
                description={
                    <>
                        {t("backups:empty.why")} {t("backups:notRestored")} {all}
                    </>
                }
                action={access.can("inventory:policy") && <AddCheckButton projectID={projectID} />}
            />
        );
    }
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <Toolbar
                actions={
                    <CollectNow
                        projectID={projectID}
                        hostID={hostID}
                        label={t("backups:host.collect")}
                        collect={() => refreshHostBackups(projectID, hostID)}
                        done={({ backups }) => {
                            reloadBackups(queryClient, projectID);
                            return t("backups:host.collected", { count: backups.length });
                        }}
                    />
                }
            >
                <CollectionStatus projectID={projectID} hostID={hostID} kind="backups" active={active} />
            </Toolbar>
            <InlineError error={error} onRetry={refetch} />
            <div className="grid grid-cols-[minmax(0,1fr)] gap-2" data-testid="host-backups">
                {data.backups
                    .toSorted((a, b) => place(a) - place(b))
                    .map((b) => (
                        <Disclosure
                            key={b.check.id}
                            summary={
                                <BackupSummary backup={b} unit={!!b.check.unit}>
                                    <span className="font-medium">{b.check.name}</span>
                                </BackupSummary>
                            }
                        >
                            <BackupFacts check={b.check} backup={b} />
                            <History projectID={projectID} hostID={hostID} check={b.check} />
                        </Disclosure>
                    ))}
            </div>
            <p className="text-xs text-text-secondary">
                {t("backups:notRestored")} {all}
            </p>
        </div>
    );
}

/** The newest file at each look, also those that are deleted by now. */
function History({ projectID, hostID, check }: { projectID: string; hostID: string; check: BackupCheck }) {
    const t = useT();
    const { items, error, refetch, hasMore, loadMore, loadingMore } = usePagedList<BackupFile>(
        [...qk.hostBackups(projectID, hostID), check.id],
        (cursor) => listBackupFiles(projectID, hostID, check.id, cursor),
    );
    if (!items) return <StateView state="loading" error={error} onRetry={refetch} />;
    if (items.length === 0) return null;
    return (
        <section aria-label={t("backups:host.history")} className="grid gap-1.5">
            <h3 className="text-sm font-medium">{t("backups:host.history")}</h3>
            <ul className="grid gap-1">
                {items.map((f) => (
                    <li key={`${f.made_at_unix} ${f.path}`} className="flex flex-wrap gap-x-3">
                        <span>{at(f.made_at_unix)}</span>
                        {!check.unit && <span>{formatBytes(f.size)}</span>}
                        <span className="font-mono text-xs wrap-anywhere">{f.path}</span>
                    </li>
                ))}
            </ul>
            {hasMore && <LoadMoreButton loading={loadingMore} onClick={loadMore} label={t("backups:more")} />}
        </section>
    );
}
