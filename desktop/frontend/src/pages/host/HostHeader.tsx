import { Archive, BellOff, FileText, Info, MoreHorizontal, Power, TerminalSquare, Trash2, Waypoints } from "lucide-react";
import { Suspense, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import CopyButton from "@/components/CopyButton";
import { lazyPart } from "@/components/lazyPart";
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
import { useHostTabs } from "@/hosttabs/tabs";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { type Host, archiveHost, getRelayPolicy, setHostRelay } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { humanizeError } from "@/lib/humanizeError";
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
import { useRejoin } from "./useRejoin";
import { OthersAtWork } from "./work/later";
import Trans from "@/i18n/Trans";
import { useT, withTexts } from "@/i18n";
import type { StillHere } from "@/components/useAction";

const ReportDialog = lazyPart(withTexts(() => import("./ReportDialog"), "alerts", "findings", "host", "inventory"), ({ onClose }) => ({
    open: true,
    onOpenChange: (open) => !open && onClose(),
}));

// Holding one of these, there is something to do on the page.
const CHANGES: readonly Permission[] = [
    "alerts:ack",
    "desktops:open",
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
    "projects:settings",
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
                    {host.machine_id_holder && !host.machine?.clone && (
                        <Badge tone="warning" title={t("host:header.sharedIdHint")}>
                            {t("host:header.sharedId")}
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
            {open && (
                <Suspense fallback={null}>
                    <ReportDialog host={host} canRefresh={live && access.can("inventory:refresh")} onClose={() => setOpen(false)} />
                </Suspense>
            )}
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
            {(access.can("alerts:ack", "hosts:manage") || (access.can("projects:settings") && !host.archived_at)) && (
                <MoreMenu host={host} access={access} live={live} />
            )}
        </div>
    );
}

// MoreMenu has what is seldom done to a host as a whole.
function MoreMenu({ host, access, live }: Pick<Props, "host" | "access"> & { live: boolean }) {
    const t = useT();
    const project = useCurrentProject();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [asking, setAsking] = useState<"mute" | "archive" | "stop" | "remove">();
    const asks = (what: typeof asking) => ({
        open: asking === what,
        onOpenChange: (open: boolean) => setAsking(open ? what : undefined),
    });

    const rejoin = useRejoin(host, asking === "archive");
    async function archive(here: StillHere) {
        await rejoin.revoke();
        await archiveHost(project.id, host.id, "");
        toast.success(t("host:archive.done"));
        left(here());
    }

    // The host is not in the lists any more.
    function left(leavePage = true) {
        for (const queryKey of [
            qk.hosts(project.id),
            qk.archivedHosts(project.id),
            qk.pendingHosts(project.id),
            qk.pendingHostsCount(project.id),
        ]) {
            void queryClient.invalidateQueries({ queryKey });
        }
        useHostTabs.getState().forget(host.id);
        if (leavePage) void navigate(projectHref(project.slug, "hosts"));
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
                    {access.can("hosts:manage") && (
                        <>
                            {live && (
                                <DropdownMenuItem onSelect={() => setAsking("stop")}>
                                    <Power />
                                    {t("host:stop.do")}
                                </DropdownMenuItem>
                            )}
                            {!live && !host.archived_at && (
                                <DropdownMenuItem onSelect={() => setAsking("archive")}>
                                    <Archive />
                                    {t("host:archive.do")}
                                </DropdownMenuItem>
                            )}
                            <DropdownMenuItem onSelect={() => setAsking("remove")}>
                                <Trash2 />
                                {t("host:remove.do")}
                            </DropdownMenuItem>
                        </>
                    )}
                    {/* Last, as it may go once it is loaded: nothing moves under the pointer. */}
                    {access.can("projects:settings") && !host.archived_at && <RelayItem host={host} />}
                </DropdownMenuContent>
            </DropdownMenu>
            {asking === "mute" && <MuteDialog projectID={project.id} hostID={host.id} onClose={() => setAsking(undefined)} />}
            <ConfirmDialog
                {...asks("archive")}
                title={t("host:archive.title", { host: hostName(host) })}
                description={t("host:archive.what")}
                confirmLabel={t("common:actions.archive")}
                onConfirm={archive}
            >
                <OthersAtWork projectID={project.id} hostIDs={[host.id]} />
                {rejoin.hint}
            </ConfirmDialog>
            <StopAgentDialog
                host={host}
                {...asks("stop")}
                onDone={() => void queryClient.invalidateQueries({ queryKey: qk.host(project.id, host.id) })}
            />
            <RemoveHostDialog host={host} live={live} {...asks("remove")} onDone={() => left()} />
        </>
    );
}

// RelayItem says whether other hosts may be connected through this one,
// where the project has that (#595).
function RelayItem({ host }: { host: Host }) {
    const t = useT();
    const queryClient = useQueryClient();
    const queryKey = qk.relayPolicy(host.project_id);
    const { data: policy } = useQuery({ queryKey, queryFn: () => getRelayPolicy(host.project_id) });
    if (!policy) return <DropdownMenuItem disabled>{t("common:state.loadingShort")}</DropdownMenuItem>;
    if (policy.enabled && policy.server_enabled && policy.refusing_hosts.includes(host.id)) return <DropdownMenuItem disabled><Waypoints />{t("host:relay.refuses")}</DropdownMenuItem>;
    const never = policy.never_hosts.includes(host.id);
    if (!(policy.enabled && policy.server_enabled) && !never) return null;

    async function change() {
        try {
            await setHostRelay(host.project_id, host.id, !never);
            toast.success(t(never ? "host:relay.allowed" : "host:relay.forbidden", { host: hostName(host) }));
        } catch (e) {
            toast.error(humanizeError(e));
        }
        void queryClient.invalidateQueries({ queryKey });
    }
    return (
        <DropdownMenuItem onSelect={() => void change()}>
            <Waypoints />
            {t(never ? "host:relay.allow" : "host:relay.forbid")}
        </DropdownMenuItem>
    );
}
