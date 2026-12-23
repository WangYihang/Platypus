import { useMemo } from "react";
import { KeyRound } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { type CredentialFile, type HostAudit, credentialFiles } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { qk } from "@/lib/queryKeys";
import { type TableState, useTableState } from "@/lib/useTableState";

import { formatModeDetail } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import { AuditCoverage } from "../shared/AuditFindings";
import AuditTable from "../shared/AuditTable";
import AuditView, { type HostProps } from "../shared/AuditView";
import FileLink, { linkClass } from "../shared/FileLink";
import { ShowFlagged, flagQuery } from "../shared/flags";
import { FLAG_LABEL, credentialFileColumns, ownerOf } from "./credentialFileColumns";
import { type TextKey } from "@/i18n";

const FILTERS = ["kind", "user", "flags"] as const;
type Filters = TableState<(typeof FILTERS)[number]>;

// CredentialFilesView is the stored inventory of the files that tools keep
// credentials in, and of who can get at them (#478).
export default function CredentialFilesView({ projectID, hostID, active }: PluginUIProps) {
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
            what="the credential files"
            none="The credential files were not collected yet"
            noun="file"
            icon={<KeyRound />}
            hint="They are looked for when the agent connects, on a schedule, and with “Collect now”. No file is opened."
            queryKey={qk.hostCredentialFiles(projectID, hostID)}
            api={credentialFiles}
            findings={(finding) => <ShowFlagged finding={finding} labels={FLAG_LABEL} noun="file" show={showFiles} />}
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
    const { kind, user, flags } = state.filters;
    const columns = useMemo(() => credentialFileColumns(audit.users), [audit.users]);
    return (
        <div id="credential-files">
            <Section title="Files" aside="Found by their path; none was opened">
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
                    search="Search path or user"
                    detail={(f) => <Details file={f} />}
                    empty={<StateView state="empty" title="No credential files found" />}
                />
            </Section>
        </div>
    );
}

// closedBy says whether a directory above the file keeps other users out.
function closedBy(f: CredentialFile) {
    if (f.closed_by) return <span className="font-mono wrap-anywhere">{f.closed_by}</span>;
    return f.dirs_unknown ? "Not known: a directory above could not be looked at" : "No directory above it";
}

function Details({ file: f }: { file: CredentialFile }) {
    return (
        <DataList
            items={[
                { label: "File", value: <FileLink path={f.path} /> },
                { label: "Owner", value: f.uid === undefined ? ownerOf(f) : `${ownerOf(f)} (${f.uid}:${f.gid ?? "?"})` },
                {
                    label: "Mode",
                    value: <span className="font-mono">{formatModeDetail({ mode: f.mode, isDir: false, isSymlink: false })}</span>,
                },
                { label: "Others kept out by", value: closedBy(f) },
                { label: "Changed", value: new Date(f.mtime_unix * 1000).toLocaleString() },
                { label: "Size", value: formatBytes(f.size) },
            ]}
        />
    );
}

const COUNTS: Record<string, TextKey> = { empty_files: "system:shared.emptyFiles" };

function Coverage({ audit }: { audit: HostAudit }) {
    const to = (view: string, label: string) => (
        <Link to={`../${view}`} relative="path" className={linkClass}>
            {label}
        </Link>
    );
    return (
        <AuditCoverage
            audit={audit}
            counts={COUNTS}
            of="place"
        >
            Looked at: the usual places of cloud, cluster, registry, Git, database, GPG, mail, VPN and TLS keys, and .env files
            in homes, /srv, /opt and /var/www. Not looked at: other names and places, access control lists, containers, and
            whether a file really holds a credential. See also {to("ssh", "SSH")} for SSH keys,{" "}
            {to("config", "Config audit")} for secrets inside files and {to("history", "Command history")}.
        </AuditCoverage>
    );
}
