import { useQueryClient } from "@tanstack/react-query";

import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { type AuditPage, packageAudit, type PackageFileCheck } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import { useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import AuditTable from "../shared/AuditTable";
import CollectNow from "../shared/CollectNow";
import { FILE_COLUMNS, type FileRow } from "./packageAuditColumns";
import { usePackageSummary } from "./usePackageSummary";

const NONE = [] as const;
const text = "text-xs text-text-secondary wrap-anywhere";

// InstalledFiles shows which programs and libraries differ from what their
// package installed (#476). Nobody looks until someone asks.
export default function InstalledFiles({
    listed,
    ...host
}: Pick<PluginUIProps, "projectID" | "hostID" | "active"> & {
    /** How many of the changed files are stored. */
    listed: number;
}) {
    const { projectID, hostID } = host;
    const queryClient = useQueryClient();
    const queryKey = qk.hostPackageAudit(projectID, hostID);
    // A search of its own: ?q= is the updates'.
    const state = useTableState(NONE, undefined, "file");
    const summary = usePackageSummary(host).data;
    if (!summary) return null; // the summary above says why
    const check = summary.items.find((i) => i.file_check)?.file_check;
    return (
        <Section
            title="Changed programs and libraries"
            aside={
                <CollectNow
                    projectID={projectID}
                    hostID={hostID}
                    label="Check files"
                    collect={() => packageAudit.checkFiles(projectID, hostID)}
                    done={(res) => {
                        void queryClient.invalidateQueries({ queryKey });
                        return `Files checked, ${res.changed_total || "none"} changed`;
                    }}
                />
            }
        >
            <CheckResult check={check} listed={listed} />
            {listed > 0 && (
                <AuditTable<FileRow>
                    {...host}
                    id="changed-files"
                    noun="file"
                    audit={{ items_total: listed }}
                    queryKey={queryKey}
                    // The server returns items of this type only.
                    list={(...args) => packageAudit.list(...args) as Promise<AuditPage<FileRow>>}
                    filter={{ type: ["changed_file"] }}
                    state={state}
                    columns={FILE_COLUMNS}
                    rowID={({ changed_file: f }) => f.path}
                    search="Search path"
                    empty={<StateView state="empty" title="No changed files found" />}
                />
            )}
        </Section>
    );
}

function CheckResult({ check, listed }: { check?: PackageFileCheck; listed: number }) {
    if (!check) {
        return (
            <p className={text}>
                Not checked yet. The package manager compares every installed file with its checksum, which can take over a minute.
            </p>
        );
    }
    const checked = new Date(check.checked_at_unix * 1000);
    return (
        <div className="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
            {check.changed_total > 0 ? (
                <Badge dot tone="warning">
                    {check.changed_total} changed
                </Badge>
            ) : (
                <Badge dot tone={check.not_read ? "neutral" : "success"}>
                    None found
                </Badge>
            )}
            <span className={text}>
                <span title={checked.toLocaleString()}>Checked {fromNow(checked)}</span>
                {check.changed_total > listed && ` · the first ${listed} are listed`}
                {check.not_read > 0 && ` · ${check.not_read} could not be read, so nobody knows about them`}
            </span>
        </div>
    );
}
