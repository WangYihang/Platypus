import { ChevronRight, Plus, Tag, TerminalSquare } from "lucide-react";
import type { ReactNode } from "react";
import { useNavigate } from "react-router-dom";

import OsName from "@/components/OsName";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { hostHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { Host } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { useHost } from "@/lib/queries/hosts";
import { hostPending, hostState } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";
import HostTags from "@/pages/host/HostTags";
import PrepareBar from "@/preparation/PrepareBar";
import { usePreparation } from "@/preparation/usePreparation";
import { logHost, useTerminals, whyNoTerminal } from "@/terminal/terminals";
import { useT } from "@/i18n";

interface Props {
    arrived: Host;
    /** How many more came meanwhile. */
    others: number;
    onMore: () => void;
}

/** The host of the command is online: how far it is, and what one can do next. */
export default function ArrivedStep({ arrived, others, onMore }: Props) {
    const t = useT();
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const { data: host = arrived } = useHost(project.id, arrived.id);
    const { data: p } = usePreparation(host, true);
    const navigate = useNavigate();
    const { showLog, openShell } = useTerminals();
    const pending = hostPending(host);
    const { tone, label } = hostState(host);
    // The dialog covers the dock, and leaving the list of hosts closes it.
    const go = (then: () => void) => {
        void navigate(hostHref(project.slug, host.id));
        then();
    };
    const phase = p?.state === "failed" ? "failed" : p?.state === "done" ? "ready" : "running";
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-6 py-1" data-testid="enroll-wizard-arrived">
            <div>
                <div className="flex items-center gap-3">
                    <span className="truncate text-base font-semibold text-text-primary">{hostName(host)}</span>
                    <Badge tone={tone} dot className="text-sm font-normal">
                        {label}
                    </Badge>
                </div>
                <p className="mt-1 flex flex-wrap items-center gap-x-4 text-sm text-text-secondary">
                    <OsName host={host} />
                    {host.primary_ip && <span className="font-mono">{host.primary_ip}</span>}
                    {others > 0 && <span>{t("prepare:arrived.others", { count: others })}</span>}
                </p>
            </div>
            {pending && <p className="text-sm text-text-secondary">{t("prepare:arrived.pending")}</p>}
            {p?.round && <PrepareBar projectID={project.id} hostID={host.id} p={p} phase={phase} access={access} onLog={() => go(() => showLog({ host: logHost(host) }))} />}
            <ul className="divide-y divide-border rounded-md border border-border">
                <Next
                    icon={<TerminalSquare />}
                    title={t("prepare:arrived.terminal")}
                    what={whyNoTerminal(host, access) ?? t("prepare:arrived.terminalWhat")}
                    disabled={!!whyNoTerminal(host, access)}
                    onClick={() => go(() => openShell({ projectID: project.id, host }))}
                />
                {access.can("hosts:annotate") && (
                    <li className="flex flex-wrap items-center gap-x-3 px-3 py-2 text-sm">
                        <Tag className="size-4 shrink-0 text-text-secondary" />
                        <span className="font-medium text-text-primary">{t("prepare:arrived.tags")}</span>
                        <span className="min-w-0 truncate text-text-secondary max-sm:hidden">{t("prepare:arrived.tagsWhat")}</span>
                        <span className="ml-auto [&>div]:mt-0">
                            <HostTags projectID={project.id} hostID={host.id} />
                        </span>
                    </li>
                )}
                <Next icon={<Plus />} title={t("prepare:arrived.more")} what={t("prepare:arrived.moreWhat")} onClick={onMore} />
            </ul>
        </div>
    );
}

function Next({ icon, title, what, disabled, onClick }: { icon: ReactNode; title: string; what: string; disabled?: boolean; onClick: () => void }) {
    return (
        <li>
            <Button
                variant="ghost"
                disabled={disabled}
                onClick={onClick}
                className="h-auto w-full justify-start gap-3 rounded-none px-3 py-2.5 text-text-secondary"
            >
                {icon}
                <span className="font-medium whitespace-nowrap text-text-primary">{title}</span>
                <span className="truncate font-normal text-text-secondary max-sm:hidden">{what}</span>
                <ChevronRight className="ml-auto" />
            </Button>
        </li>
    );
}
