import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import type { GitRepository } from "@/lib/api";

import { filterOptions, flagsColumn } from "../shared/flags";

const TYPE_LABEL: Record<GitRepository["type"], string> = { normal: "Normal", bare: "Bare", worktree: "Worktree" };

// The rules of internal/gitrepos/rules.go.
export const FLAG_LABEL: Record<string, string> = {
    credential_in_config: "Has a credential",
    writable_by_others: "Anyone can write",
    in_web_root: "In the web root",
};

export const TRAIT_LABEL: Record<string, string> = {
    shallow: "part of the history",
    submodules: "submodules",
    hooks: "active hooks",
    runs_programs: "settings that start programs",
};

/** The branch, or the commit when none is checked out. */
export function headOf(r: Pick<GitRepository, "branch" | "commit">): string {
    if (r.branch) return r.branch;
    return r.commit ? `${r.commit.slice(0, 10)} (no branch)` : "Nothing yet";
}

export function upstreamText(r: Pick<GitRepository, "upstream" | "in_sync">): string | undefined {
    if (!r.upstream) return undefined;
    if (r.in_sync === undefined) return r.upstream;
    return `${r.upstream}, ${r.in_sync ? "the same" : "different"} at the last fetch`;
}

export const remoteText = (m: GitRepository["remotes"][number]) =>
    `${m.name} ${m.url}${m.credential ? " (a credential was left out)" : ""}`;

const secondary = "text-text-secondary";

export function repositoryColumns(users: readonly string[]): ServerColumn<GitRepository>[] {
    return [
        {
            id: "path",
            header: "Repository",
            primary: true,
            cell: (r) => <span className="font-mono text-xs wrap-anywhere">{r.path}</span>,
        },
        {
            id: "branch",
            header: "Branch",
            phone: "left",
            cell: (r) => (
                <>
                    <span className="font-mono text-xs wrap-anywhere">{headOf(r)}</span>
                    {r.state && <div className="text-xs text-text-muted">In a {r.state}</div>}
                </>
            ),
        },
        {
            id: "remote",
            header: "Remote",
            className: secondary,
            cell: ({ remotes: [first, ...rest] }) =>
                first ? (
                    <>
                        <span className="font-mono text-xs wrap-anywhere">{first.url}</span>
                        {rest.length > 0 && <div className="text-xs text-text-muted">and {rest.length} more</div>}
                    </>
                ) : (
                    <span className="text-text-muted">None</span>
                ),
        },
        {
            id: "changed",
            header: "Last change",
            phone: "right",
            className: secondary,
            cell: (r) => (r.changed_unix ? <Ago at={new Date(r.changed_unix * 1000)} /> : "Not known"),
        },
        {
            id: "type",
            header: "Type",
            className: secondary,
            filter: { options: filterOptions(TYPE_LABEL) },
            cell: (r) => TYPE_LABEL[r.type] ?? r.type,
        },
        {
            id: "user",
            header: "Home of",
            className: secondary,
            filter: { chip: "User", single: true, mono: true, options: users.map((value) => ({ value })) },
            cell: (r) => (r.user ? <span className="font-mono wrap-anywhere">{r.user}</span> : "None"),
        },
        flagsColumn<GitRepository>(FLAG_LABEL),
    ];
}
