import { useMemo } from "react";
import { FolderGit2 } from "lucide-react";

import DataList from "@/components/DataList";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { type GitRepository, type HostAudit, gitRepositories } from "@/lib/api";
import { nameOf } from "@/lib/nouns";
import { qk } from "@/lib/queryKeys";
import { type TableState, useTableState } from "@/lib/useTableState";

import { formatModeDetail } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import { AuditCoverage } from "../shared/AuditFindings";
import AuditTable from "../shared/AuditTable";
import AuditView, { type HostProps } from "../shared/AuditView";
import { list, text } from "../shared/details";
import { ShowFlagged, flagQuery } from "../shared/flags";
import { flagLabels, headOf, remoteText, repositoryColumns, stateWord, upstreamText } from "./repositories";
import { locale, useT, word } from "@/i18n";

const FILTERS = ["type", "user", "flags"] as const;

// RepositoriesView is the stored inventory of the host's Git repositories
// (#448).
export default function RepositoriesView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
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
            what={t("collected:repositories.what")}
            noun={[nameOf(t, "repository", 1), nameOf(t, "repository")]}
            icon={<FolderGit2 />}
            hint={t("collected:repositories.hint")}
            queryKey={qk.hostGitRepositories(projectID, hostID)}
            api={gitRepositories}
            findings={(f) => <ShowFlagged finding={f} labels={flagLabels(t)} what={nameOf(t, "repository")} show={show} />}
        >
            {(audit) => (
                <>
                    <Repositories {...host} audit={audit} state={state} />
                    <AuditCoverage
                        audit={audit}
                        counts={{}}
                        one={t("collected:coverage.place")}
                        many={t("collected:coverage.places")}
                        none={t("collected:coverage.allRead")}
                    >
                        {t("collected:repositories.coverage")}
                    </AuditCoverage>
                </>
            )}
        </AuditView>
    );
}

function Repositories({ audit, state, ...host }: HostProps & { audit: HostAudit; state: TableState<(typeof FILTERS)[number]> }) {
    const t = useT();
    const { type, user, flags } = state.filters;
    const columns = useMemo(() => repositoryColumns(t, audit.users), [t, audit.users]);
    return (
        <div id="repositories">
            <Section title={t("collected:repositories.title")} aside={t("collected:repositories.aside")}>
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
                    search={t("collected:repositories.search")}
                    detail={(r) => <Details repo={r} />}
                    empty={<StateView state="empty" title={t("collected:repositories.none")} />}
                />
            </Section>
        </div>
    );
}

const time = (unix?: number) => unix && new Date(unix * 1000).toLocaleString(locale());

function Details({ repo: r }: { repo: GitRepository }) {
    const t = useT();
    return (
        <DataList
            items={[
                { label: t("collected:repositories.checkedOut"), value: <span className="font-mono wrap-anywhere">{headOf(r)}</span> },
                ...text(t("collected:repositories.commit"), r.commit && <span className="font-mono wrap-anywhere">{r.commit}</span>),
                ...text(t("collected:repositories.follows"), upstreamText(r)),
                ...text(t("collected:repositories.notFinished"), r.state && stateWord(r.state)),
                ...list(t("collected:repositories.remotes"), r.remotes.map(remoteText)),
                ...text(t("collected:repositories.worktreeOf"), r.main && <span className="font-mono wrap-anywhere">{r.main}</span>),
                ...text(t("collected:repositories.lastFetch"), time(r.fetched_unix)),
                { label: t("collected:facts.owner"), value: r.owner || (r.uid === undefined ? t("collected:facts.notReported") : `uid ${r.uid}`) },
                {
                    label: t("collected:facts.mode"),
                    value: <span className="font-mono">{formatModeDetail({ mode: r.mode, isDir: true, isSymlink: false })}</span>,
                },
                ...text(t("collected:repositories.has"), r.traits.map((trait) => word("collected:repositories.traits", trait)).join(t("collected:separator"))),
            ]}
        />
    );
}
