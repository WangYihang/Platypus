import { useMemo } from "react";
import { KeyRound } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { type CredentialFile, type HostAudit, credentialFiles } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { nameOf } from "@/lib/nouns";
import { qk } from "@/lib/queryKeys";
import { type TableState, useTableState } from "@/lib/useTableState";

import { formatModeDetail } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import { AuditCoverage } from "../shared/AuditFindings";
import AuditTable from "../shared/AuditTable";
import AuditView, { type HostProps } from "../shared/AuditView";
import FileLink, { linkClass } from "../shared/FileLink";
import { ShowFlagged, flagQuery } from "../shared/flags";
import { credentialFileColumns, flagLabels, ownerOf } from "./credentialFileColumns";
import { locale, type T, useT } from "@/i18n";
import Trans from "@/i18n/Trans";

const FILTERS = ["kind", "user", "flags"] as const;
type Filters = TableState<(typeof FILTERS)[number]>;

// CredentialFilesView is the stored inventory of the files that tools keep
// credentials in, and of who can get at them (#478).
export default function CredentialFilesView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const host = { projectID, hostID, active };
    const state = useTableState(FILTERS);
    const showFiles = (flag: string) => {
        state.setFilter("flags", [flag]);
        document.getElementById("credential-files")?.scrollIntoView({ block: "start" });
    };
    return (
        <AuditView
            {...host}
            kind="credential_files"
            what={t("collected:credentials.what")}
            noun={[nameOf(t, "file", 1), nameOf(t, "file")]}
            icon={<KeyRound />}
            hint={t("collected:credentials.hint")}
            queryKey={qk.hostCredentialFiles(projectID, hostID)}
            api={credentialFiles}
            findings={(finding) => <ShowFlagged finding={finding} labels={flagLabels(t)} what={nameOf(t, "file")} show={showFiles} />}
        >
            {(audit) => (
                <>
                    <Files {...host} audit={audit} state={state} />
                    <Coverage audit={audit} />
                </>
            )}
        </AuditView>
    );
}

function Files({ audit, state, ...host }: HostProps & { audit: HostAudit; state: Filters }) {
    const t = useT();
    const { kind, user, flags } = state.filters;
    const columns = useMemo(() => credentialFileColumns(t, audit.users), [t, audit.users]);
    return (
        <div id="credential-files">
            <Section title={t("collected:credentials.title")} aside={t("collected:credentials.byPath")}>
                <AuditTable<CredentialFile>
                    {...host}
                    id="credential-files"
                    noun="file"
                    audit={audit}
                    queryKey={qk.hostCredentialFiles(host.projectID, host.hostID)}
                    list={credentialFiles.list}
                    filter={{ type: kind, user: user[0], ...flagQuery(flags) }}
                    state={state}
                    columns={columns}
                    rowID={(f) => f.path}
                    search={t("collected:credentials.search")}
                    detail={(f) => <Details file={f} />}
                    empty={<StateView state="empty" title={t("collected:credentials.none")} />}
                />
            </Section>
        </div>
    );
}

// closedBy says whether a directory above the file keeps other users out.
function closedBy(t: T, f: CredentialFile) {
    if (f.closed_by) return <span className="font-mono wrap-anywhere">{f.closed_by}</span>;
    return t(f.dirs_unknown ? "collected:credentials.closedUnknown" : "collected:credentials.closedByNone");
}

function Details({ file: f }: { file: CredentialFile }) {
    const t = useT();
    return (
        <DataList
            items={[
                { label: t("collected:facts.file"), value: <FileLink path={f.path} /> },
                { label: t("collected:facts.owner"), value: f.uid === undefined ? ownerOf(f) : `${ownerOf(f)} (${f.uid}:${f.gid ?? "?"})` },
                {
                    label: t("collected:facts.mode"),
                    value: <span className="font-mono">{formatModeDetail({ mode: f.mode, isDir: false, isSymlink: false })}</span>,
                },
                { label: t("collected:credentials.closedBy"), value: closedBy(t, f) },
                { label: t("collected:facts.changed"), value: new Date(f.mtime_unix * 1000).toLocaleString(locale()) },
                { label: t("collected:facts.size"), value: formatBytes(f.size) },
            ]}
        />
    );
}


function Coverage({ audit }: { audit: HostAudit }) {
    const t = useT();
    const to = (view: string) => <Link to={`../${view}`} relative="path" className={linkClass} />;
    return (
        <AuditCoverage
            audit={audit}
            counts={{ empty_files: t("collected:credentials.emptyFiles") }}
            one={t("collected:coverage.place")}
            many={t("collected:coverage.places")}
            none={t("collected:coverage.allRead")}
        >
            <Trans
                k="collected:credentials.coverage"
                parts={{ ssh: to("ssh"), config: to("config"), history: to("history") }}
            />
        </AuditCoverage>
    );
}
