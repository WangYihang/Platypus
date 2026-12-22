import { Archive, FileText, Info, MoreHorizontal, RotateCw, TerminalSquare } from "lucide-react";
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
import { hostState } from "@/lib/time";
import { ShellPickerButton } from "@/terminal/ShellMenu";
import { useTerminals, whyNoTerminal } from "@/terminal/terminals";

import { latencyText } from "./format";
import HostTags from "./HostTags";
import ReportDialog from "./ReportDialog";

// Holding one of these, there is something to do on the page.
const CHANGES: readonly Permission[] = [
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
];

interface Props {
    host: Host;
    access: Access;
    live: boolean;
    refreshing: boolean;
    onRefresh: () => void;
}

// HostHeader is the heading of a host's page: what it is, how it is doing,
// its tags, and what can be done with it.
export default function HostHeader({ host, access, live, refreshing, onRefresh }: Props) {
    const state = hostState(host);
    const pending = host.approval_status === "pending";
    const latency = latencyText(host);
    const readOnly = access.known && !access.can(...CHANGES);
    return (
        <div className="flex flex-wrap items-start justify-between gap-4" data-testid="host-header">
            <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <h1 className="min-w-0 text-xl font-semibold tracking-tight wrap-anywhere">{hostName(host)}</h1>
                    <Badge tone={state.tone} dot className="gap-2 text-sm font-normal">
                        {state.label}
                    </Badge>
                    {host.archived_at && <Badge tone="neutral">Archived</Badge>}
                    {latency && (
                        <span className="text-sm text-text-secondary" title="Round trip between the server and the agent">
                            <span className="sr-only">Latency </span>
                            {latency}
                        </span>
                    )}
                    {host.approval_status === "rejected" && <Badge tone="danger">Rejected</Badge>}
                    {host.fingerprint_fallback && (
                        <Badge tone="warning" title="The agent did not report a stable machine ID, so another host could be taken for this one">
                            Weak identity
                        </Badge>
                    )}
                </div>
                <p className="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1 text-text-secondary">
                    <OsName host={host} />
                    {host.primary_ip && (
                        <span className="flex items-center gap-1">
                            <span className="font-mono">{host.primary_ip}</span>
                            <CopyButton iconOnly text={host.primary_ip} label="Copy IP address" />
                        </span>
                    )}
                    <span>
                        {pending ? "Enrolled " : "Last seen "}
                        <RelativeTime value={pending ? host.first_seen_at : host.last_seen_at} online={live} />
                    </span>
                </p>
                <HostTags projectID={host.project_id} hostID={host.id} />
            </div>
            <div className="flex flex-wrap items-center gap-2">
                {readOnly && (
                    <p className="flex min-h-8 items-center gap-2 text-text-secondary">
                        <Info className="size-3.5 shrink-0" />
                        Your role lets you look but not change anything.
                    </p>
                )}
                <ReportButton host={host} access={access} live={live} />
                {!readOnly && (
                    <Actions host={host} access={access} live={live} refreshing={refreshing} onRefresh={onRefresh} />
                )}
            </div>
        </div>
    );
}

function ReportButton({ host, access, live }: Pick<Props, "host" | "access" | "live">) {
    const [open, setOpen] = useState(false);
    return (
        <>
            <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
                <FileText />
                Report
            </Button>
            {open && <ReportDialog host={host} canRefresh={live && access.can("inventory:refresh")} onClose={() => setOpen(false)} />}
        </>
    );
}

function Actions({ host, access, live, refreshing, onRefresh }: Props) {
    const { openShell } = useTerminals();
    const why = whyNoTerminal(host, access);
    const open = (shell?: string) => openShell({ projectID: host.project_id, host, shell });
    return (
        <div className="flex items-center gap-2">
            {why || !live ? (
                <span title={why ?? "The host is offline"} className="inline-flex">
                    <Button size="sm" variant="outline" disabled>
                        <TerminalSquare />
                        Open terminal
                    </Button>
                </span>
            ) : (
                <span className="inline-flex">
                    <Button size="sm" className="rounded-r-none" onClick={() => open()}>
                        <TerminalSquare />
                        Open terminal
                    </Button>
                    <ShellPickerButton os={host.os} hostId={host.id} onOpen={open} />
                </span>
            )}
            <MoreMenu host={host} access={access} live={live} refreshing={refreshing} onRefresh={onRefresh} />
        </div>
    );
}

function MoreMenu({ host, access, live, refreshing, onRefresh }: Props) {
    const project = useCurrentProject();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const [archiving, setArchiving] = useState(false);

    async function archive() {
        await archiveHost(project.id, host.id, "");
        toast.success("Host archived");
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
                    <Button size="icon-sm" variant="outline" aria-label="More actions" loading={refreshing}>
                        <MoreHorizontal />
                    </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="min-w-50">
                    <DropdownMenuItem disabled={!live} onSelect={onRefresh}>
                        <RotateCw />
                        Refresh now
                    </DropdownMenuItem>
                    {access.can("hosts:manage") && !host.archived_at && (
                        <DropdownMenuItem onSelect={() => setArchiving(true)}>
                            <Archive />
                            Archive host…
                        </DropdownMenuItem>
                    )}
                </DropdownMenuContent>
            </DropdownMenu>
            <ConfirmDialog
                open={archiving}
                onOpenChange={setArchiving}
                title={`Archive ${hostName(host)}?`}
                description="It drops out of the fleet list and the approval queue. Its terminal recordings, security scans and config audits are kept, and you can restore it from Hosts, Archived. If the agent reconnects, the host comes back on its own."
                confirmLabel="Archive"
                onConfirm={archive}
            />
        </>
    );
}
