import { Cable, Eye, FolderDown, FolderUp, ListChecks, type LucideIcon, MonitorUp, SquareChevronRight, SquareTerminal } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { Link } from "react-router-dom";

import ConfirmDialog from "@/components/ConfirmDialog";
import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { useCurrentProject } from "@/layout/ProjectShell";
import { sharedHref, taskHref } from "@/layout/nav";
import { type Host, type HostWorkItem, endTerminal } from "@/lib/api";
import type { Access } from "@/lib/permissions";
import { personName } from "@/lib/personName";
import { qk } from "@/lib/queryKeys";
import { useHostWork } from "@/lib/queries/hostWork";

import { workList } from "./others";

const ICONS: Record<HostWorkItem["kind"], LucideIcon> = {
    terminal: SquareTerminal, shared_terminal: SquareTerminal, desktop: MonitorUp, shared_desktop: MonitorUp, download: FolderDown, upload: FolderUp, command: SquareChevronRight, ssh: SquareTerminal, tunnel: Cable, task: ListChecks,
};

// HostWork is who works on the host now. Nothing when nobody does, and one
// line when it is only the caller.
export default function HostWork({ host, access }: { host: Host; access: Access }) {
    const t = useT();
    const { data } = useHostWork(host.project_id, access, host.id);
    if (!data?.work.length) return null;
    if (data.work.every((w) => w.mine)) {
        return <p className="text-sm text-text-secondary" data-testid="host-work">{t("work:onlyYou", { work: workList(t, data.work) })}</p>;
    }
    const mayEnd = access.can("projects:settings");
    return (
        <Section title={t("work:title")}>
            <ul className="max-h-80 divide-y overflow-y-auto rounded-lg border" data-testid="host-work">
                {data.work.map((w) => <Row key={w.id} work={w}>{mayEnd && ofOther(w) && <SessionOfOther projectID={host.project_id} work={w} mayLookOn={access.can("recordings:read")} />}</Row>)}
            </ul>
            {mayEnd && data.work.some(ofOther) && <p className="mt-2 text-xs text-text-secondary">{t("work:looksOnHint")}</p>}
        </Section>
    );
}

const ofOther = (w: HostWorkItem) => (w.kind === "terminal" || w.kind === "desktop") && !w.mine;

/** What an administrator can do with the terminal or desktop of somebody else. */
function SessionOfOther({ projectID, work: w, mayLookOn }: { projectID: string; work: HostWorkItem; mayLookOn: boolean }) {
    const t = useT();
    const { slug } = useCurrentProject();
    const client = useQueryClient();
    const [ending, setEnding] = useState(false);
    const name = personName(t, w.username);
    const what = w.kind === "desktop" ? "desktop" : "terminal";
    const end = async () => {
        await endTerminal(projectID, w.id);
        void client.invalidateQueries({ queryKey: qk.hostWork(projectID, w.host_id) });
    };
    return (
        <span className="flex shrink-0 gap-2">
            {mayLookOn && (
                <Button size="sm" variant="outline" asChild>
                    <Link to={sharedHref(slug, w.id, true)}><Eye />{t("work:lookOn")}</Link>
                </Button>
            )}
            <Button size="sm" variant="outline" className="text-danger" onClick={() => setEnding(true)}>{t("work:end.button")}</Button>
            <ConfirmDialog
                open={ending}
                onOpenChange={setEnding}
                title={t(`work:end.title.${what}`, { name })}
                description={t(`work:end.description.${what}`, { name })}
                confirmLabel={t(`work:end.confirm.${what}`)}
                destructive
                onConfirm={end}
            />
        </span>
    );
}

function Row({ work: w, children }: { work: HostWorkItem; children?: ReactNode }) {
    const t = useT();
    const { slug } = useCurrentProject();
    const Icon = ICONS[w.kind];
    const task = w.task_kind && t(`tasks:kind.${w.task_kind}`);
    return (
        <li className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5 text-sm">
            <Icon className="size-4 shrink-0 text-text-secondary" />
            <span className="flex min-w-0 grow flex-wrap items-center gap-x-2">
                <span className="font-medium break-all">{w.automatic ? t("work:automatic") : personName(t, w.username)}</span>
                {w.mine && <Badge tone="neutral">{t("work:you")}</Badge>}
                <span className="text-text-secondary">
                    {w.task_id ? <Link to={taskHref(slug, w.task_id)} className="text-text-primary hover:underline">{task}</Link> : (task ?? t(`work:kind.${w.kind}`))}
                </span>
                {w.host_user && (
                    <span className="text-text-secondary">
                        <Trans k="common:asHostUser" values={{ user: w.host_user }} parts={{ user: <Mono /> }} />
                    </span>
                )}
            </span>
            <span className="shrink-0 text-text-secondary"><Trans k="work:started" parts={{ time: <RelativeTime value={new Date(w.started_at_ms)} /> }} /></span>
            {!!w.detached_at_ms && <span className="shrink-0 text-text-secondary"><Trans k="work:unattended" parts={{ time: <RelativeTime value={new Date(w.detached_at_ms)} /> }} /></span>}
            {children}
        </li>
    );
}
