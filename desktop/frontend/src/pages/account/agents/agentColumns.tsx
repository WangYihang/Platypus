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

import TokenReach from "../tokens/TokenReach";
import { accessOf } from "./access";
import { type T, useT } from "@/i18n";

interface Context {
    t: T;
    info?: MCPInfo;
    projects: readonly Project[];
    revoke: (token: AccountPAT) => void;
}

const live = (pat: AccountPAT) => !pat.revoked && new Date(pat.expires_at) > new Date();

function state(t: T, pat: AccountPAT) {
    if (pat.revoked) return <Badge>{t("account:agents.state.revoked")}</Badge>;
    if (!live(pat)) return <Badge tone="warning">{t("account:agents.state.expired")}</Badge>;
    return pat.mcp_client ? (
        <Badge tone="success" dot>
            {t("account:agents.state.active")}
        </Badge>
    ) : (
        <Badge dot>{t("account:agents.state.new")}</Badge>
    );
}

export const agentColumns = ({ t, info, projects, revoke }: Context): CompleteColumn<AccountPAT>[] => [
    {
        id: "name",
        header: t("common:labels.name"),
        primary: true,
        cell: (pat) => (
            <>
                {pat.name}
                {pat.mcp_client && (
                    <div className="text-xs font-normal text-text-secondary">{pat.mcp_client.replace("/", " ")}</div>
                )}
            </>
        ),
    },
    { id: "state", header: t("account:agents.state.title"), phone: "right", cell: (pat) => state(t, pat) },
    {
        id: "access",
        header: t("account:agents.access"),
        phone: "below",
        className: "whitespace-normal",
        cell: (pat) => (
            <span title={pat.scopes.join("\n")}>
                {accessOf(pat, info)}
                {pat.scopes.includes("hosts:exec") && (
                    <Badge tone="warning" className="ml-2">
                        {t("account:agents.commands")}
                    </Badge>
                )}
                {(!pat.all_projects || pat.addresses) && (
                    <span className="block text-xs text-text-secondary">
                        <TokenReach token={pat} />
                    </span>
                )}
            </span>
        ),
    },
    {
        id: "last_used",
        header: t("account:tokens.lastUsed"),
        phone: "left",
        className: "text-text-secondary",
        cell: (pat) => (pat.last_used_at ? <RelativeTime value={pat.last_used_at} /> : t("account:tokens.never")),
    },
    {
        id: "expires",
        header: t("account:tokens.expires"),
        className: "text-text-secondary",
        cell: (pat) => <RelativeTime value={pat.expires_at} />,
    },
    {
        id: "actions",
        header: t("common:column.actions"),
        actions: true,
        phone: "beside",
        cell: (pat) => (
            <span className="flex justify-end gap-1">
                {pat.mcp_client && <ActivityLink token={pat} projects={projects} />}
                {!pat.revoked && (
                    <Button
                        variant="ghost"
                        size="icon-sm"
                        className="text-danger hover:text-danger"
                        onClick={() => revoke(pat)}
                        aria-label={t("account:tokens.revoke.one", { name: pat.name })}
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
    const t = useT();
    const label = t("account:agents.activityOf", { name: token.name });
    const to = (p: Project) => projectHref(p.slug, `activity/events?token=${token.token_id}&scope=all`);
    const [project, ...more] = projects;
    if (!project) return null;
    if (more.length === 0) {
        return (
            <Button asChild variant="ghost" size="icon-sm">
                <Link to={to(project)} aria-label={label} title={label}>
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
                <DropdownMenuLabel>{t("account:agents.activityIn")}</DropdownMenuLabel>
                {projects.map((p) => (
                    <DropdownMenuItem key={p.id} asChild>
                        <Link to={to(p)}>{p.name}</Link>
                    </DropdownMenuItem>
                ))}
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
