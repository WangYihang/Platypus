import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Copy, Pencil, Play, Trash2 } from "lucide-react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import ConfirmDialog from "@/components/ConfirmDialog";
import CopyBlock from "@/components/CopyBlock";
import { ScopeText } from "@/components/HostScope";
import PageShell from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { newScriptHref, scriptHref } from "@/layout/nav";
import { type Script, deleteScript } from "@/lib/api";
import { statusOf } from "@/lib/apiError";
import { useScript } from "@/lib/queries/scripts";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

import RunScriptDialog from "./RunScriptDialog";
import ScriptRuns from "./ScriptRuns";
import { KEPT_RUNS, at, howItRuns, savedBy, whenItRuns } from "./scripts";
import { t, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

// ScriptPage is one saved script: its runs, its text and when it runs.
export default function ScriptPage() {
    const t = useT(); // the parts below follow it
    const project = useCurrentProject();
    const { scriptId = "" } = useParams();
    const { data: script, error, refetch } = useScript(project.id, scriptId);
    if (script) return <Loaded key={script.id} script={script} />;
    return (
        <PageShell back={{ to: scriptHref(project.slug), label: t("layout:nav.scripts") }} title={t("tasks:script")}>
            {statusOf(error) === 404 ? (
                <StateView state="empty" title={t("scripts:gone.title")} description={t("scripts:gone.why")} />
            ) : (
                <StateView state="loading" what={t("scripts:theScript")} error={error} onRetry={refetch} />
            )}
        </PageShell>
    );
}

function Loaded({ script }: { script: Script }) {
    const project = useCurrentProject();
    return (
        <PageShell
            back={{ to: scriptHref(project.slug), label: t("layout:nav.scripts") }}
            title={script.name}
            subtitle={
                <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <span>
                        <ScopeText {...script.scope} />
                    </span>
                    <span>{whenItRuns(script)}</span>
                </span>
            }
            actions={<Actions script={script} />}
        >
            <Notices script={script} />
            <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_20rem]">
                <div className="grid min-w-0 gap-4">
                    <Card
                        header={t("scripts:runs.title")}
                        actions={<span className="text-xs text-text-secondary">{t("scripts:runs.kept", { n: KEPT_RUNS })}</span>}
                    >
                        <ScriptRuns script={script} />
                    </Card>
                    <Card header={t("scripts:text.title")} actions={<span className="text-xs text-text-secondary">{howItRuns(script)}</span>}>
                        <CopyBlock text={script.text ?? ""} />
                    </Card>
                </div>
                <div className="grid gap-4">
                    {!script.stopped_at_ms && (script.schedule || script.new_hosts) && (
                        <Card header={t("scripts:column.schedule")}>
                            {!!script.next_run_at_ms && <p className="text-sm">{t("scripts:schedule.next", { time: at(script.next_run_at_ms) })}</p>}
                            {script.new_hosts && <p className="text-sm">{t("scripts:newHosts.only")}</p>}
                            <p className="mt-2 text-xs text-text-muted">{t("scripts:schedule.right", { who: savedBy(script) })}</p>
                        </Card>
                    )}
                    <Card header={t("scripts:changed.title")}>
                        <p className="text-sm">
                            <Trans
                                k="scripts:changedBy"
                                values={{ who: savedBy(script) }}
                                parts={{ time: <RelativeTime value={new Date(script.updated_at_ms)} /> }}
                            />
                        </p>
                        <p className="mt-2 text-xs text-text-muted">{t("scripts:changed.before")}</p>
                    </Card>
                </div>
            </div>
        </PageShell>
    );
}

function Notices({ script: s }: { script: Script }) {
    return (
        <>
            {s.unreadable && <Alert tone="danger">{t("scripts:text.unreadable")}</Alert>}
            {!!s.stopped_at_ms && (
                <Alert tone="warning" title={t("scripts:stopped")}>
                    {t("scripts:stoppedLong", { who: savedBy(s) })}
                </Alert>
            )}
            {s.skipped && !!s.skipped_at_ms && (
                <Alert tone="warning" title={t("scripts:skipped.title", { time: at(s.skipped_at_ms) })}>
                    {t(`scripts:skipped.${s.skipped}`)}
                </Alert>
            )}
        </>
    );
}

function Actions({ script }: { script: Script }) {
    const project = useCurrentProject();
    const client = useQueryClient();
    const navigate = useNavigate();
    const [open, setOpen] = useState<"run" | "delete" | null>(null);
    const maySave = useAccess(project.id).hostTags.length === 0;
    return (
        <>
            {maySave && (
                <>
                    <Button size="sm" variant="outline" onClick={() => setOpen("delete")}>
                        <Trash2 />
                        {t("common:actions.delete")}
                    </Button>
                    <Button asChild size="sm" variant="outline">
                        <Link to={newScriptHref(project.slug, script.id)}>
                            <Copy />
                            {t("common:actions.copy")}
                        </Link>
                    </Button>
                    <Button asChild size="sm" variant="outline">
                        <Link to={scriptHref(project.slug, script.id, "edit")}>
                            <Pencil />
                            {t("common:actions.edit")}
                        </Link>
                    </Button>
                </>
            )}
            <Button size="sm" disabled={script.unreadable} onClick={() => setOpen("run")}>
                <Play />
                {t("scripts:run.open")}
            </Button>
            {open === "run" && <RunScriptDialog script={script} onClose={() => setOpen(null)} />}
            <ConfirmDialog
                open={open === "delete"}
                onOpenChange={(o) => !o && setOpen(null)}
                title={t("scripts:delete.title", { name: script.name })}
                description={t("scripts:delete.why")}
                confirmLabel={t("scripts:delete.do")}
                destructive
                onConfirm={async (here) => {
                    await deleteScript(project.id, script.id);
                    toast.success(t("scripts:delete.done", { name: script.name }));
                    if (here()) void navigate(scriptHref(project.slug), { replace: true });
                    client.removeQueries({ queryKey: qk.script(project.id, script.id) });
                    await client.invalidateQueries({ queryKey: qk.scriptList(project.id) });
                }}
            />
        </>
    );
}
