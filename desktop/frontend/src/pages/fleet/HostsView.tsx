import { useMemo } from "react";
import { AppWindow, Columns3, FileSearch, Monitor } from "lucide-react";
import { useNavigate } from "react-router-dom";

import DataTable from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useTabActions } from "@/hosttabs/useOpenHosts";
import { compareHref, hostHref, logSearchHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import {
    type Host,
    type HostFacet,
    MAX_COMPARE_HOSTS,
    MIN_COMPARE_HOSTS,
    listMatchingHosts,
    MAX_LOG_SEARCH_HOSTS,
} from "@/lib/api";
import { noneInLimit } from "@/lib/hostLimit";
import { hostName } from "@/lib/hostName";
import {
    DECIDED,
    HOST_FILTERS,
    HOSTS_BY_NAME,
    hostListQuery,
    useHostFilters,
    useHostPages,
    usePendingHosts,
} from "@/lib/queries/hosts";
import { useAccess } from "@/lib/useAccess";
import { useTableState } from "@/lib/useTableState";

import AgentUpgradeBanner from "./AgentUpgradeBanner";
import { useAgentUpgradeSummary } from "./agentUpgrades";
import { BulkActionButtons, TagBulkMenu, useBulkActions } from "./bulk/bulkActions";
import EnrollAgentButton from "./enroll/EnrollAgentButton";
import { useFleetPollMs } from "./fleetPolling";
import { hostColumns } from "./hostColumns";
import HostsViewSwitch from "./HostsViewSwitch";
import PendingHosts from "./PendingHosts";
import PluginUpdatesPanel from "./PluginUpdatesPanel";
import HostLimitNote from "./HostLimitNote";
import LostHostsNotice from "./LostHostsNotice";
import { useT } from "@/i18n";

// HostsView is the host list, with what needs an admin's attention in it.
export default function HostsView() {
    const project = useCurrentProject();
    return (
        <PageBody>
            {/* The key: one project's rows never stand in for another's. */}
            <HostsTable key={project.id} />
        </PageBody>
    );
}

function HostsTable() {
    const t = useT();
    const project = useCurrentProject();
    const { can } = useAccess(project.id);
    const navigate = useNavigate();
    const { openInTabs } = useTabActions();
    const pollMs = useFleetPollMs();
    const state = useTableState(HOST_FILTERS, HOSTS_BY_NAME);
    const { filters, toggleFilter } = state;
    const { data: values } = useHostFilters(project.id, pollMs);
    const { data: pending = [] } = usePendingHosts(project.id, pollMs);
    const { data: upgrades } = useAgentUpgradeSummary(project.id);
    const bulk = useBulkActions(project.id);
    const columns = useMemo(
        () => hostColumns({ t, values, upgrades, tags: filters.tag, onToggleTag: (tag) => toggleFilter("tag", tag) }),
        [t, values, upgrades, filters.tag, toggleFilter],
    );

    const query = hostListQuery(state);
    const page = useHostPages(project.id, query, pollMs);
    const loadAll = () => listMatchingHosts(project.id, query);
    const total = page.first?.total;

    return (
        <>
            <DataTable<Host>
                mode="server"
                id="hosts"
                noun="host"
                state={state}
                columns={columns}
                page={page}
                total={total}
                totalUnfiltered={values && sum(values.status.filter((f) => DECIDED.includes(f.value)))}
                loadAll={loadAll}
                rowID={hostID}
                rowHref={(h) => hostHref(project.slug, h.id)}
                search={t("hosts:search")}
                selection={{
                    label: hostName,
                    actions: (hosts) => (
                        <>
                            <Button size="sm" variant="outline" title={t("layout:hostTabs.openAllHint")} onClick={() => openInTabs(hosts)}>
                                <AppWindow />
                                {t("layout:hostTabs.openAll")}
                            </Button>
                            <CompareButton slug={project.slug} hosts={hosts} />
                            {can("files:read") && (
                                <Button size="sm" variant="outline" disabled={hosts.length > MAX_LOG_SEARCH_HOSTS} onClick={() => void navigate(logSearchHref(project.slug, hosts.map(hostID)))}>
                                    <FileSearch />
                                    {t("hosts:searchLogs")}
                                </Button>
                            )}
                            <BulkActionButtons hosts={hosts} actions={bulk.actions} start={bulk.start} />
                        </>
                    ),
                }}
                toolbar={
                    <TagBulkMenu
                        tags={filters.tag}
                        total={total ?? 0}
                        loadAll={loadAll}
                        actions={bulk.actions}
                        start={bulk.start}
                    />
                }
                leading={<HostsViewSwitch value="hosts" />}
                notice={
                    <>
                        <HostLimitNote projectID={project.id} />
                        <LostHostsNotice projectID={project.id} values={values} />
                        {/* Agents too old for the current plugins (#408).
                            Renders nothing when no host is affected. */}
                        <AgentUpgradeBanner projectID={project.id} />
                        {/* Plugins with a newer marketplace version (#475). */}
                        {can("plugins:read") && can("plugins:manage") && <PluginUpdatesPanel projectID={project.id} slug={project.slug} />}
                    </>
                }
                banner={pending.length > 0 && <PendingHosts hosts={pending} />}
                empty={<NoHosts projectID={project.id} pending={pending.length > 0} />}
            />
            {bulk.dialog}
        </>
    );
}

// CompareButton opens the selected hosts side by side.
function CompareButton({ slug, hosts }: { slug: string; hosts: readonly Host[] }) {
    const t = useT();
    const navigate = useNavigate();
    const fits = hosts.length >= MIN_COMPARE_HOSTS && hosts.length <= MAX_COMPARE_HOSTS;
    return (
        <Button
            size="sm"
            variant="outline"
            disabled={!fits}
            title={fits ? undefined : t("hosts:compare.hint", { min: MIN_COMPARE_HOSTS, max: MAX_COMPARE_HOSTS })}
            onClick={() => void navigate(compareHref(slug, hosts.map(hostID)))}
        >
            <Columns3 />
            {t("hosts:compare.do")}
        </Button>
    );
}

const hostID = (h: Host) => h.id;
const sum = (facets: HostFacet[]) => facets.reduce((n, f) => n + f.count, 0);

function NoHosts({ projectID, pending }: { projectID: string; pending: boolean }) {
    const t = useT();
    const access = useAccess(projectID);
    const limited = noneInLimit(access);
    if (limited) return <StateView state="empty" icon={<Monitor />} {...limited} />;
    if (pending) {
        return (
            <StateView
                state="empty"
                icon={<Monitor />}
                title={t("hosts:none.approved")}
                description={t("hosts:none.approvedHint")}
            />
        );
    }
    return (
        <StateView
            state="empty"
            icon={<Monitor />}
            title={t("hosts:none.title")}
            description={t("hosts:none.hint")}
            action={access.can("hosts:enroll") && <EnrollAgentButton />}
        />
    );
}
