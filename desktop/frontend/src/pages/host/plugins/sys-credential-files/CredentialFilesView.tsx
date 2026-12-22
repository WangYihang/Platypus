import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import DataTable from "@/components/DataTable";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { type AuditPage, type CredentialFile, type HostAudit, credentialFiles } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { type TableState, useTableState } from "@/lib/useTableState";

import { formatMode, formatModeOctal } from "../../files/paths";
import type { PluginUIProps } from "../registry";
import AuditFindings, { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import FileLink, { linkClass } from "../shared/FileLink";
import { ShowFlagged, flagQuery } from "../shared/flags";
import { FLAG_LABEL, credentialFileColumns, ownerOf } from "./credentialFileColumns";

const FILTERS = ["kind", "user", "flags"] as const;
type Filters = TableState<(typeof FILTERS)[number]>;

// CredentialFilesView is the stored inventory of the files that tools keep
// credentials in, and of who can get at them (#478).
export default function CredentialFilesView({ projectID, hostID, active }: PluginUIProps) {
    const key = qk.hostCredentialFiles(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => credentialFiles.get(projectID, hostID), enabled: active });
    const state = useTableState(FILTERS);
    const audit = query.data;
    if (!audit) {
        return <StateView state="loading" what="the credential files" error={query.error} onRetry={query.refetch} />;
    }
    const showFiles = (flag: string) => {
        state.setFilter("flags", [flag]);
        document.getElementById("credential-files")?.scrollIntoView({ block: "start" });
    };
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                projectID={projectID}
                hostID={hostID}
                active={active}
                kind="credential_files"
                audit={audit}
                query={query}
                queryKey={key}
                collect={() => credentialFiles.refresh(projectID, hostID)}
                collected={(res) => `${res.items} ${res.items === 1 ? "file" : "files"}`}
            />
            {audit.collected ? (
                <>
                    <AuditFindings
                        audit={audit}
                        more={(finding) => (
                            <ShowFlagged finding={finding} labels={FLAG_LABEL} what="files" show={showFiles} />
                        )}
                    />
                    <Files projectID={projectID} hostID={hostID} active={active} audit={audit} state={state} />
                    <Coverage audit={audit} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<KeyRound />}
                    title="The credential files were not collected yet"
                    description="They are looked for when the agent connects, on a schedule, and with “Collect now”. No file is opened."
                />
            )}
        </div>
    );
}

function Files({
    projectID,
    hostID,
    active,
    audit,
    state,
}: Pick<PluginUIProps, "projectID" | "hostID" | "active"> & { audit: HostAudit; state: Filters }) {
    const { kind, user, flags } = state.filters;
    const filter = { q: state.q.trim(), type: kind, user: user[0], ...flagQuery(flags) };
    const files = usePagedList<CredentialFile, AuditPage<CredentialFile>>(
        // Below the head's key, so collecting reloads both.
        [...qk.hostCredentialFiles(projectID, hostID), "files", filter],
        (cursor) => credentialFiles.list(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    const columns = useMemo(() => credentialFileColumns(audit.users), [audit.users]);
    return (
        <div id="credential-files">
            <Section title="Files" aside="Found by their path; none was opened">
                <DataTable<CredentialFile>
                    mode="server"
                    id="credential-files"
                    noun="file"
                    state={state}
                    columns={columns}
                    page={files}
                    total={files.first?.total}
                    totalUnfiltered={audit.items_total}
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
                    value: <span className="font-mono">{`${formatMode(f.mode, false, false)} (${formatModeOctal(f.mode)})`}</span>,
                },
                { label: "Others kept out by", value: closedBy(f) },
                { label: "Changed", value: new Date(f.mtime_unix * 1000).toLocaleString() },
                { label: "Size", value: formatBytes(f.size) },
            ]}
        />
    );
}

const COUNTS: Record<string, string> = { empty_files: "empty files" };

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
            one="place"
            many="places"
            none="Every place that was looked at could be read."
        >
            Looked at: the usual places of cloud, cluster, registry, Git, database, GPG, mail, VPN and TLS keys, and .env files
            in homes, /srv, /opt and /var/www. Not looked at: other names and places, access control lists, containers, and
            whether a file really holds a credential. See also {to("ssh", "SSH")} for SSH keys,{" "}
            {to("config", "Config audit")} for secrets inside files and {to("history", "Command history")}.
        </AuditCoverage>
    );
}
