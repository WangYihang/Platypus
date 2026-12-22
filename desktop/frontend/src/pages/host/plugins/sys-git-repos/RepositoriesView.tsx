import { useMemo } from "react";
import { FolderGit2 } from "lucide-react";

import DataList from "@/components/DataList";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { type GitRepository, type HostAudit, gitRepositories } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { type TableState, useTableState } from "@/lib/useTableState";

import { formatModeDetail } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import { AuditCoverage } from "../shared/AuditFindings";
import AuditTable from "../shared/AuditTable";
import AuditView, { type HostProps } from "../shared/AuditView";
import { list, text } from "../shared/details";
import { ShowFlagged, flagQuery } from "../shared/flags";
import { FLAG_LABEL, headOf, remoteText, repositoryColumns, TRAIT_LABEL, upstreamText } from "./repositories";

const FILTERS = ["type", "user", "flags"] as const;

// RepositoriesView is the stored inventory of the host's Git repositories
// (#448).
export default function RepositoriesView({ projectID, hostID, active }: PluginUIProps) {
    const host = { projectID, hostID, active };
    const state = useTableState(FILTERS);
    const show = (flag: string) => {
        state.setFilter("flags", [flag]);
        document.getElementById("repositories")?.scrollIntoView({ block: "start" });
    };
    return (
        <AuditView
            {...host}
            kind="git_repositories"
            what="Git repositories"
            noun={["repository", "repositories"]}
            icon={<FolderGit2 />}
            hint="They are looked for when the agent connects, on a schedule, and with “Collect now”. Git is not run."
            queryKey={qk.hostGitRepositories(projectID, hostID)}
            api={gitRepositories}
            findings={(f) => <ShowFlagged finding={f} labels={FLAG_LABEL} what="repositories" show={show} />}
        >
            {(audit) => (
                <>
                    <Repositories {...host} audit={audit} state={state} />
                    <AuditCoverage audit={audit} counts={{}} one="place" many="places" none="Every place that was looked at could be read.">
                        Looked at: homes, /srv, /opt and /var/www, six directories deep. Not known, because Git is not run: whether files
                        are changed, how far a branch is ahead, and who made the last commit. Not looked at: other places, network file
                        systems, containers and submodules.
                    </AuditCoverage>
                </>
            )}
        </AuditView>
    );
}

function Repositories({ audit, state, ...host }: HostProps & { audit: HostAudit; state: TableState<(typeof FILTERS)[number]> }) {
    const { type, user, flags } = state.filters;
    const columns = useMemo(() => repositoryColumns(audit.users), [audit.users]);
    return (
        <div id="repositories">
            <Section title="Repositories" aside="Passwords in addresses stay on the host">
                <AuditTable<GitRepository>
                    {...host}
                    id="repositories"
                    noun="repository"
                    audit={audit}
                    queryKey={qk.hostGitRepositories(host.projectID, host.hostID)}
                    list={gitRepositories.list}
                    filter={{ type, user: user[0], ...flagQuery(flags) }}
                    state={state}
                    columns={columns}
                    rowID={(r) => r.path}
                    search="Search path, branch or remote"
                    detail={(r) => <Details repo={r} />}
                    empty={<StateView state="empty" title="No Git repositories found" />}
                />
            </Section>
        </div>
    );
}

const time = (unix?: number) => unix && new Date(unix * 1000).toLocaleString();

function Details({ repo: r }: { repo: GitRepository }) {
    return (
        <DataList
            items={[
                { label: "Checked out", value: <span className="font-mono wrap-anywhere">{headOf(r)}</span> },
                ...text("Commit", r.commit && <span className="font-mono wrap-anywhere">{r.commit}</span>),
                ...text("Follows", upstreamText(r)),
                ...text("Not finished", r.state),
                ...list("Remotes", r.remotes.map(remoteText)),
                ...text("Worktree of", r.main && <span className="font-mono wrap-anywhere">{r.main}</span>),
                ...text("Last fetch", time(r.fetched_unix)),
                { label: "Owner", value: r.owner || (r.uid === undefined ? "Not reported" : `uid ${r.uid}`) },
                {
                    label: "Mode",
                    value: <span className="font-mono">{formatModeDetail({ mode: r.mode, isDir: true, isSymlink: false })}</span>,
                },
                ...text("Has", r.traits.map((t) => TRAIT_LABEL[t] ?? t).join(", ")),
            ]}
        />
    );
}
