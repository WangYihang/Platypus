import { useMemo } from "react";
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
import { type FileRow, fileColumns } from "./packageAuditColumns";
import { usePackageSummary } from "./usePackageSummary";
import { locale, useT } from "@/i18n";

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
    const t = useT();
    const { projectID, hostID } = host;
    const queryClient = useQueryClient();
    const queryKey = qk.hostPackageAudit(projectID, hostID);
    // A search of its own: ?q= is the updates'.
    const state = useTableState(NONE, undefined, "file");
    const columns = useMemo(() => fileColumns(t), [t]);
    const summary = usePackageSummary(host).data;
    if (!summary) return null; // the summary above says why
    const check = summary.items.find((i) => i.file_check)?.file_check;
    return (
        <Section
            title={t("system:packageAudit.files.title")}
            aside={
                <CollectNow
                    projectID={projectID}
                    hostID={hostID}
                    label={t("system:packageAudit.files.check")}
                    collect={() => packageAudit.checkFiles(projectID, hostID)}
                    done={(res) => {
                        void queryClient.invalidateQueries({ queryKey });
                        return t(res.changed_total ? "system:packageAudit.files.checkedSome" : "system:packageAudit.files.checkedNone", {
                            n: res.changed_total,
                        });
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
                    columns={columns}
                    rowID={({ changed_file: f }) => f.path}
                    search={t("system:packageAudit.files.search")}
                    empty={<StateView state="empty" title={t("system:packageAudit.files.none")} />}
                />
            )}
        </Section>
    );
}

function CheckResult({ check, listed }: { check?: PackageFileCheck; listed: number }) {
    const t = useT();
    if (!check) {
        return (
            <p className={text}>
                {t("system:packageAudit.files.notChecked")}
            </p>
        );
    }
    const checked = new Date(check.checked_at_unix * 1000);
    return (
        <div className="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
            {check.changed_total > 0 ? (
                <Badge dot tone="warning">
                    {t("system:packageAudit.files.changed", { n: check.changed_total })}
                </Badge>
            ) : (
                <Badge dot tone={check.not_read ? "neutral" : "success"}>
                    {t("system:packageAudit.files.noneFound")}
                </Badge>
            )}
            <span className={text}>
                <span title={checked.toLocaleString(locale())}>{t("system:packageAudit.files.checked", { when: fromNow(checked) })}</span>
                {check.changed_total > listed && ` · ${t("system:shared.firstListed", { n: listed })}`}
                {check.not_read > 0 && ` · ${t("system:packageAudit.files.notRead", { n: check.not_read })}`}
            </span>
        </div>
    );
}
