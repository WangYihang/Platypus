import { useMemo } from "react";
import type { TFunction } from "i18next";
import { ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useLocation } from "react-router-dom";

import DataTable, { type FilterLook, type FilterValues, type ServerColumn } from "@/components/DataTable";
import HostLink from "@/components/HostLink";
import Mono from "@/components/Mono";
import PageShell from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Goto } from "@/layout/Redirect";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type ProjectFindingsPage, type SecurityFinding, type Severity, listProjectFindings } from "@/lib/api";
import { useHostFilter } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { fromNow } from "@/lib/time";
import { useTableState } from "@/lib/useTableState";

import FindingText from "./host/FindingText";

const FILTERS = ["severity", "category", "host_id"] as const;
const SEVERITIES: Severity[] = ["critical", "high", "medium", "low", "info"];
const CATEGORIES = ["integrity", "kernel", "sysctl", "ssh", "filesystem", "accounts", "cron", "network", "audit", "system"];

// SecurityPage is the open findings of every host, from the last scan of
// each, worst first. A host's own are on its Security view.
export default function SecurityPage() {
    const { search } = useLocation();
    const repeated = oneValueEach(search);
    if (repeated) return <Goto to={`?${repeated}`} />;
    return <Findings />;
}

// oneValueEach is search with the lists of links such as
// ?severity=critical,high as one parameter per value, null if it has none.
function oneValueEach(search: string): string | null {
    const params = new URLSearchParams(search);
    const lists = (["severity", "category"] as const).filter((id) => params.get(id)?.includes(","));
    for (const id of lists) {
        const values = params.getAll(id).flatMap((v) => v.split(","));
        params.delete(id);
        for (const v of values) if (v) params.append(id, v);
    }
    return lists.length > 0 ? params.toString() : null;
}

function Findings() {
    const { t } = useTranslation("security");
    const project = useCurrentProject();
    const state = useTableState(FILTERS);
    const { q, filters } = state;
    const host = useHostFilter(project.id, filters.host_id);
    const columns = useMemo(() => findingColumns(t, project.slug, host), [t, project.slug, host]);
    const query = {
        q: q.trim(),
        severity: filters.severity as Severity[],
        category: [...filters.category],
        host_id: filters.host_id[0],
    };
    const page = usePagedList<SecurityFinding, ProjectFindingsPage>(
        qk.projectSecurityFindings(project.id, query),
        (cursor) => listProjectFindings(project.id, { ...query, cursor }),
        { keepPrevious: true },
    );
    return (
        <PageShell title={t("page.title")} subtitle={t("page.subtitle")}>
            <DataTable<SecurityFinding>
                key={project.id}
                mode="server"
                id="findings"
                noun="finding"
                state={state}
                columns={columns}
                page={page}
                total={page.first?.total}
                totalCapped={page.first?.total_capped}
                rowID={(f) => f.id}
                detail={(f) => <FindingDetail finding={f} />}
                search={t("filter.search")}
                empty={
                    <StateView
                        state="empty"
                        icon={<ShieldCheck />}
                        title={t("empty.title")}
                        description={t("empty.subtitle")}
                    />
                }
            />
        </PageShell>
    );
}

function FindingDetail({ finding }: { finding: SecurityFinding }) {
    const { t } = useTranslation("security");
    return (
        <div className="grid max-w-prose gap-2">
            <FindingText finding={finding} />
            {!!finding.scanned_at_unix && (
                <span className="text-xs text-text-muted">
                    {t("lastScanned", { when: fromNow(new Date(finding.scanned_at_unix * 1000)) })}
                </span>
            )}
        </div>
    );
}

const findingColumns = (
    t: TFunction<"security">,
    slug: string,
    host: FilterLook & FilterValues,
): ServerColumn<SecurityFinding>[] => {
    const category = (c: string) => t(`category.${c}`, { defaultValue: c });
    return [
        {
            id: "severity",
            header: t("table.severity"),
            phone: "beside",
            cell: (f) => <Badge tone={severityTone(f.severity)}>{t(`severity.${f.severity}`)}</Badge>,
            filter: { options: SEVERITIES.map((s) => ({ value: s, label: t(`severity.${s}`) })) },
        },
        {
            id: "title",
            header: t("table.title"),
            primary: true,
            className: "whitespace-normal",
            cell: (f) => <span className="font-medium">{f.title}</span>,
        },
        {
            id: "host_id",
            header: t("table.host"),
            phone: "left",
            cell: (f) =>
                f.host_id && <HostLink project={slug} id={f.host_id} name={f.host_name} view="security" />,
            filter: host,
        },
        {
            id: "category",
            header: t("table.category"),
            phone: "right",
            className: "text-text-secondary",
            cell: (f) => category(f.category),
            filter: { options: CATEGORIES.map((c) => ({ value: c, label: category(c) })) },
        },
        {
            id: "check",
            header: t("table.check"),
            className: "text-text-secondary",
            cell: (f) => <Mono>{f.check_id || f.finding_id}</Mono>,
        },
        {
            id: "scanned",
            header: "Scanned",
            hidden: true,
            className: "text-text-secondary",
            cell: (f) => <RelativeTime value={f.scanned_at_unix ? new Date(f.scanned_at_unix * 1000) : null} />,
        },
    ];
};
