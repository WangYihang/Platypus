import { Archive, BellOff, FileText, Info, MoreHorizontal, Power, TerminalSquare, Trash2 } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import CopyButton from "@/components/CopyButton";
import OsName from "@/components/OsName";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { type Host, archiveHost } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { qk } from "@/lib/queryKeys";
import type { Access, Permission } from "@/lib/permissions";
import { usePageTitle } from "@/lib/pageTitle";
import { hostState } from "@/lib/time";
import { MuteDialog } from "@/pages/alerts/mutes/later";
import { ShellPickerButton } from "@/terminal/ShellMenu";
import { useTerminals, whyNoTerminal } from "@/terminal/terminals";

import { RemoveHostDialog, StopAgentDialog } from "./AgentEnd";
import { latencyText } from "./format";
import HostTags from "./HostTags";
import ReportDialog from "./ReportDialog";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// Holding one of these, there is something to do on the page.
const CHANGES: readonly Permission[] = [
    "alerts:ack",
    "files:delete",
    "files:write",
    "hosts:annotate",
    "hosts:exec",
    "hosts:manage",
    "hosts:scan",
    "hosts:upgrade",
    "inventory:refresh",
    "plugins:manage",
    "rpc:invoke",
    "tunnels:open",
];

interface Props {
    host: Host;
    access: Access;
    live: boolean;
    /** The view that is open. */
    view?: { title: string };
}

// HostHeader is the heading of a host's page: what it is, how it is doing,
// its tags, and what can be done with it.
export default function HostHeader({ host, access, live, view }: Props) {
    const t = useT();
    const heading = usePageTitle(view?.title);
    const state = hostState(host);
    const pending = host.approval_status === "pending";
    const latency = latencyText(host);
    const readOnly = access.known && !access.can(...CHANGES);
    return (
        <div className="flex flex-wrap items-start justify-between gap-4" data-testid="host-header">
            <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <h1 ref={heading} className="min-w-0 text-xl font-semibold tracking-tight wrap-anywhere">{hostName(host)}</h1>
                    <Badge tone={state.tone} dot className="gap-2 text-sm font-normal">
                        {state.label}
                    </Badge>
                    {host.archived_at && <Badge tone="neutral">{t("host:header.archived")}</Badge>}
                    {latency && (
                        <span className="text-sm text-text-secondary" title={t("host:header.latencyHint")}>
                            <span className="sr-only">{t("host:header.latency")}</span>
                            {latency}
                        </span>
                    )}
                    {host.approval_status === "rejected" && <Badge tone="danger">{t("host:header.rejected")}</Badge>}
                    {host.fingerprint_fallback && (
                        <Badge
                            tone="warning"
                            title={t(host.machine_id_holder ? "host:header.sharedIdHint" : "host:header.weakIdentityHint")}
                        >
                            {t(host.machine_id_holder ? "host:header.sharedId" : "host:header.weakIdentity")}
                        </Badge>
                    )}
                </div>
                <p className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-text-secondary">
                    <OsName host={host} />
                    {host.primary_ip && (
                        <span className="flex items-center gap-1">
                            <span className="font-mono">{host.primary_ip}</span>
                            <CopyButton iconOnly text={host.primary_ip} label={t("host:header.copyIP")} />
                        </span>
                    )}
                    <span>
                        <Trans
                            k={pending ? "host:header.enrolled" : "host:header.lastSeen"}
                            parts={{ time: <RelativeTime value={pending ? host.first_seen_at : host.last_seen_at} online={live} /> }}
                        />
                    </span>
                </p>
                <HostTags projectID={host.project_id} hostID={host.id} />
            </div>
            <div className="flex flex-wrap items-center gap-2">
                {readOnly && (
                    <p className="flex min-h-8 items-center gap-2 text-text-secondary">
                        <Info className="size-3.5 shrink-0" />
                        {t("host:header.readOnly")}
                    </p>
                )}
                <ReportButton host={host} access={access} live={live} />
                {!readOnly && <Actions host={host} access={access} live={live} />}
            </div>
        </div>
    );
}

function ReportButton({ host, access, live }: Pick<Props, "host" | "access" | "live">) {
    const t = useT();
    const [open, setOpen] = useState(false);
    return (
        <>
            <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
                <FileText />
                {t("host:header.report")}
            </Button>
            {open && <ReportDialog host={host} canRefresh={live && access.can("inventory:refresh")} onClose={() => setOpen(false)} />}
        </>
    );
}

function Actions({ host, access, live }: Omit<Props, "view">) {
    const t = useT();
    const { openShell } = useTerminals();
    const why = whyNoTerminal(host, access);
    const open = (shell?: string) => openShell({ projectID: host.project_id, host, shell });
    return (
        <div className="flex items-center gap-2">
            {why || !live ? (
                <span title={why ?? t("common:host.isOffline")} className="inline-flex">
                    <Button size="sm" variant="outline" disabled>
                        <TerminalSquare />
                        {t("host:header.openTerminal")}
                    </Button>
                </span>
            ) : (
                <span className="inline-flex">
                    <Button size="sm" className="rounded-r-none" onClick={() => open()}>
                        <TerminalSquare />
                        {t("host:header.openTerminal")}
                    </Button>
                    <ShellPickerButton os={host.os} hostId={host.id} onOpen={open} />
                </span>
            )}
            {access.can("alerts:ack", "hosts:manage") && <MoreMenu host={host} access={access} live={live} />}
        </div>
    );
}

// MoreMenu has what is seldom done to a host as a whole.
function MoreMenu({ host, access, live }: Omit<Props, "view">) {
    const t = useT();
    const project = useCurrentProject();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const manages = access.can("hosts:manage");
    const [asking, setAsking] = useState<"mute" | "archive" | "stop" | "remove">();
    const asks = (what: typeof asking) => ({
        open: asking === what,
        onOpenChange: (open: boolean) => setAsking(open ? what : undefined),
    });

    async function archive() {
        await archiveHost(project.id, host.id, "");
        toast.success(t("host:archive.done"));
        left();
    }

    // The host is not in the lists any more.
    function left() {
        for (const queryKey of [
            qk.hosts(project.id),
            qk.archivedHosts(project.id),
            qk.pendingHosts(project.id),
            qk.pendingHostsCount(project.id),
        ]) {
            void queryClient.invalidateQueries({ queryKey });
        }
        void navigate(projectHref(project.slug, "hosts"));
    }

    return (
        <>
            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <Button size="icon-sm" variant="outline" aria-label={t("common:actions.more")}>
                        <MoreHorizontal />
                    </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="min-w-50">
                    {access.can("alerts:ack") && (
                        <DropdownMenuItem onSelect={() => setAsking("mute")}>
                            <BellOff />
                            {t("alerts:mute.openAlerts")}
                        </DropdownMenuItem>
                    )}
                    {manages && live && (
                        <DropdownMenuItem onSelect={() => setAsking("stop")}>
                            <Power />
                            {t("host:stop.do")}
                        </DropdownMenuItem>
                    )}
                    {manages && !live && !host.archived_at && (
                        <DropdownMenuItem onSelect={() => setAsking("archive")}>
                            <Archive />
                            {t("host:archive.do")}
                        </DropdownMenuItem>
                    )}
                    {manages && (
                        <DropdownMenuItem onSelect={() => setAsking("remove")}>
                            <Trash2 />
                            {t("host:remove.do")}
                        </DropdownMenuItem>
                    )}
                </DropdownMenuContent>
            </DropdownMenu>
            {asking === "mute" && <MuteDialog projectID={project.id} hostID={host.id} onClose={() => setAsking(undefined)} />}
            <ConfirmDialog
                {...asks("archive")}
                title={t("host:archive.title", { host: hostName(host) })}
                description={t("host:archive.what")}
                confirmLabel={t("common:actions.archive")}
                onConfirm={archive}
            />
            <StopAgentDialog
                host={host}
                {...asks("stop")}
                onDone={() => void queryClient.invalidateQueries({ queryKey: qk.host(project.id, host.id) })}
            />
            <RemoveHostDialog host={host} live={live} {...asks("remove")} onDone={left} />
        </>
    );
}
