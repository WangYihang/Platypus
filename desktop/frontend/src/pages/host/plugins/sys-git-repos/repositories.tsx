import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import type { GitRepository } from "@/lib/api";

import { flagsColumn } from "../shared/flags";
import { type T, t, word } from "@/i18n";

const TYPES = ["normal", "bare", "worktree"] as const satisfies readonly GitRepository["type"][];

// The rules of internal/hostfacts/gitrepos/rules.go.
const FLAGS = ["credential_in_config", "writable_by_others", "in_web_root"] as const;
export const flagLabels = (t: T): Record<string, string> =>
    Object.fromEntries(FLAGS.map((f) => [f, t(`collected:repositories.flags.${f}`)]));

/** The branch, or the commit when none is checked out. */
export function headOf(r: Pick<GitRepository, "branch" | "commit">): string {
    if (r.branch) return r.branch;
    return r.commit ? t("collected:repositories.noBranch", { commit: r.commit.slice(0, 10) }) : t("collected:repositories.nothingYet");
}

export function upstreamText(r: Pick<GitRepository, "upstream" | "in_sync">): string | undefined {
    if (!r.upstream) return undefined;
    if (r.in_sync === undefined) return r.upstream;
    return t(r.in_sync ? "collected:repositories.inSync" : "collected:repositories.notInSync", { upstream: r.upstream });
}

export const remoteText = (m: GitRepository["remotes"][number]) =>
    m.credential ? t("collected:repositories.withoutCredential", { name: m.name, url: m.url }) : `${m.name} ${m.url}`;

/** What was begun and not ended, such as a merge. */
export const stateWord = (state: string) => word("collected:repositories.states", state);

const secondary = "text-text-secondary";

export function repositoryColumns(t: T, users: readonly string[]): ServerColumn<GitRepository>[] {
    return [
        {
            id: "path",
            header: t("collected:repositories.repository"),
            primary: true,
            cell: (r) => <span className="font-mono text-xs wrap-anywhere">{r.path}</span>,
        },
        {
            id: "branch",
            header: t("collected:repositories.branch"),
            phone: "left",
            cell: (r) => (
                <>
                    <span className="font-mono text-xs wrap-anywhere">{headOf(r)}</span>
                    {r.state && <div className="text-xs text-text-muted">{t("collected:repositories.in", { state: stateWord(r.state) })}</div>}
                </>
            ),
        },
        {
            id: "remote",
            header: t("collected:repositories.remote"),
            className: secondary,
            cell: ({ remotes: [first, ...rest] }) =>
                first ? (
                    <>
                        <span className="font-mono text-xs wrap-anywhere">{first.url}</span>
                        {rest.length > 0 && <div className="text-xs text-text-muted">{t("collected:facts.more", { n: rest.length })}</div>}
                    </>
                ) : (
                    <span className="text-text-muted">{t("collected:facts.none")}</span>
                ),
        },
        {
            id: "changed",
            header: t("collected:repositories.lastChange"),
            phone: "right",
            className: secondary,
            cell: (r) => (r.changed_unix ? <Ago at={new Date(r.changed_unix * 1000)} /> : t("collected:facts.notKnown")),
        },
        {
            id: "type",
            header: t("collected:facts.type"),
            className: secondary,
            filter: { options: TYPES.map((value) => ({ value, label: t(`collected:repositories.types.${value}`) })) },
            cell: (r) => word("collected:repositories.types", r.type),
        },
        {
            id: "user",
            header: t("collected:facts.homeOf"),
            className: secondary,
            filter: { chip: t("collected:facts.user"), single: true, mono: true, options: users.map((value) => ({ value })) },
            cell: (r) => (r.user ? <span className="font-mono wrap-anywhere">{r.user}</span> : t("collected:facts.none")),
        },
        flagsColumn<GitRepository>(flagLabels(t)),
    ];
}
