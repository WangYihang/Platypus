import { History, Trash2 } from "lucide-react";
import { Link } from "react-router-dom";

import type { CompleteColumn } from "@/components/DataTable";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { projectHref } from "@/layout/nav";
import type { AccountPAT, MCPInfo, Project } from "@/lib/api";

import { accessOf } from "./access";

interface Context {
    info?: MCPInfo;
    projects: readonly Project[];
    revoke: (token: AccountPAT) => void;
}

const live = (t: AccountPAT) => !t.revoked && new Date(t.expires_at) > new Date();

function state(t: AccountPAT) {
    if (t.revoked) return <Badge>Revoked</Badge>;
    if (!live(t)) return <Badge tone="warning">Expired</Badge>;
    return t.mcp_client ? (
        <Badge tone="success" dot>
            Active
        </Badge>
    ) : (
        <Badge dot>Not connected yet</Badge>
    );
}

export const agentColumns = ({ info, projects, revoke }: Context): CompleteColumn<AccountPAT>[] => [
    {
        id: "name",
        header: "Name",
        primary: true,
        cell: (t) => (
            <>
                {t.name}
                {t.mcp_client && (
                    <div className="text-xs font-normal text-text-secondary">{t.mcp_client.replace("/", " ")}</div>
                )}
            </>
        ),
    },
    { id: "state", header: "State", phone: "right", cell: state },
    {
        id: "access",
        header: "Access",
        phone: "below",
        className: "whitespace-normal",
        cell: (t) => (
            <span title={t.scopes.join("\n")}>
                {accessOf(t, info)}
                {t.scopes.includes("hosts:exec") && (
                    <Badge tone="warning" className="ml-2">
                        Commands
                    </Badge>
                )}
            </span>
        ),
    },
    {
        id: "last_used",
        header: "Last used",
        phone: "left",
        className: "text-text-secondary",
        cell: (t) => (t.last_used_at ? <RelativeTime value={t.last_used_at} /> : "Never"),
    },
    {
        id: "expires",
        header: "Expires",
        className: "text-text-secondary",
        cell: (t) => <RelativeTime value={t.expires_at} />,
    },
    {
        id: "actions",
        header: "Actions",
        actions: true,
        phone: "beside",
        cell: (t) => (
            <span className="flex justify-end gap-1">
                {t.mcp_client && <ActivityLink token={t} projects={projects} />}
                {!t.revoked && (
                    <Button
                        variant="ghost"
                        size="icon-sm"
                        className="text-danger hover:text-danger"
                        onClick={() => revoke(t)}
                        aria-label={`Revoke ${t.name}`}
                    >
                        <Trash2 />
                    </Button>
                )}
            </span>
        ),
    },
];

// ActivityLink opens what the agent did in the activity log. The log is a
// project's, so with several projects it asks which.
// scope=all adds the calls that name no project, such as list_projects.
function ActivityLink({ token, projects }: { token: AccountPAT; projects: readonly Project[] }) {
    const label = `Activity of ${token.name}`;
    const to = (p: Project) => projectHref(p.slug, `activity/events?token=${token.token_id}&scope=all`);
    if (projects.length === 0) return null;
    if (projects.length === 1) {
        return (
            <Button asChild variant="ghost" size="icon-sm">
                <Link to={to(projects[0])} aria-label={label} title={label}>
                    <History />
                </Link>
            </Button>
        );
    }
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button variant="ghost" size="icon-sm" aria-label={label} title={label}>
                    <History />
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
                <DropdownMenuLabel>What it did in</DropdownMenuLabel>
                {projects.map((p) => (
                    <DropdownMenuItem key={p.id} asChild>
                        <Link to={to(p)}>{p.name}</Link>
                    </DropdownMenuItem>
                ))}
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
