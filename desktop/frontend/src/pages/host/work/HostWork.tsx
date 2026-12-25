import { Cable, FolderDown, FolderUp, ListChecks, type LucideIcon, MonitorUp, SquareChevronRight, SquareTerminal } from "lucide-react";
import { Link } from "react-router-dom";

import Mono from "@/components/Mono";
import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import { Badge } from "@/components/ui/badge";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { useCurrentProject } from "@/layout/ProjectShell";
import { taskHref } from "@/layout/nav";
import type { Host, HostWorkItem } from "@/lib/api";
import type { Access } from "@/lib/permissions";
import { useHostWork } from "@/lib/queries/hostWork";

import { workList } from "./others";

const ICONS: Record<HostWorkItem["kind"], LucideIcon> = {
    terminal: SquareTerminal, desktop: MonitorUp, download: FolderDown, upload: FolderUp, command: SquareChevronRight, tunnel: Cable, task: ListChecks,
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
    return (
        <Section title={t("work:title")}>
            <ul className="max-h-80 divide-y overflow-y-auto rounded-lg border" data-testid="host-work">
                {data.work.map((w) => <Row key={w.id} work={w} />)}
            </ul>
        </Section>
    );
}

function Row({ work: w }: { work: HostWorkItem }) {
    const t = useT();
    const { slug } = useCurrentProject();
    const Icon = ICONS[w.kind];
    const task = w.task_kind && t(`tasks:kind.${w.task_kind}`);
    return (
        <li className="flex items-center gap-3 px-4 py-2.5 text-sm">
            <Icon className="size-4 shrink-0 text-text-secondary" />
            <span className="flex min-w-0 grow flex-wrap items-center gap-x-2">
                <span className="font-medium break-all">{w.automatic ? t("work:automatic") : w.username || t("common:deletedUser")}</span>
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
        </li>
    );
}
