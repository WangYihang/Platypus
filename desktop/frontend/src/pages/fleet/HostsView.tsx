import { useMemo } from "react";
import { Monitor } from "lucide-react";

import DataTable from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { hostHref } from "@/layout/nav";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type Host, type HostFacet, type HostQuery, listMatchingHosts } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { useHostPages, useHostFilters, usePendingHosts } from "@/lib/queries/hosts";
import { hasRole } from "@/lib/roles";
import { useProjectRole } from "@/lib/useProjectRole";
import { type TableSort, useTableState } from "@/lib/useTableState";

import AgentUpgradeBanner from "./AgentUpgradeBanner";
import { useAgentUpgradeSummary } from "./agentUpgrades";
import { BulkActionButtons, TagBulkMenu, useBulkActions } from "./bulk/bulkActions";
import EnrollAgentButton from "./enroll/EnrollAgentButton";
import { useLiveHosts } from "./fleetPolling";
import { HOST_FILTERS, hostColumns } from "./hostColumns";
import PendingHosts from "./PendingHosts";
import PluginUpdatesPanel from "./PluginUpdatesPanel";

// HostsView is the host list, with what needs an admin's attention above it.
export default function HostsView() {
    const project = useCurrentProject();
    const role = useProjectRole(project.id);
    return (
        <PageBody>
            {/* Agents too old for the current plugins (#408). Renders
                nothing when no host is affected. */}
            <AgentUpgradeBanner projectID={project.id} />
            {/* Plugins with a newer marketplace version (#475). */}
            {hasRole(role, "admin") && <PluginUpdatesPanel projectID={project.id} />}
            {/* The key: one project's rows never stand in for another's. */}
            <HostsTable key={project.id} />
        </PageBody>
    );
}

const BY_NAME: TableSort = { id: "hostname", desc: false };
// Pending hosts are in the banner, so the list leaves them out.
const DECIDED = ["online", "offline", "rejected"];

function HostsTable() {
    const project = useCurrentProject();
    const pollMs = useLiveHosts(project.id);
    const state = useTableState(HOST_FILTERS, BY_NAME);
    const { q, filters, toggleFilter } = state;
    const { data: values } = useHostFilters(project.id, pollMs);
    const { data: pending = [] } = usePendingHosts(project.id, pollMs);
    const { data: upgrades } = useAgentUpgradeSummary(project.id);
    const bulk = useBulkActions(project.id);
    const columns = useMemo(
        () => hostColumns({ values, upgrades, tags: filters.tag, onToggleTag: (tag) => toggleFilter("tag", tag) }),
        [values, upgrades, filters.tag, toggleFilter],
    );

    // An order the server does not know, from an edited link, is by name.
    const sort = state.sort && columns.some((c) => c.sort && c.id === state.sort?.id) ? state.sort : BY_NAME;
    const query: HostQuery = {
        ...filters,
        q: q.trim(),
        status: filters.status.length > 0 ? filters.status : DECIDED,
        sort: sort.id,
        desc: sort.desc,
    };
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
                search="Search name, OS or IP"
                selection={
                    bulk.actions.length > 0
                        ? {
                              label: hostName,
                              actions: (hosts) => <BulkActionButtons hosts={hosts} actions={bulk.actions} start={bulk.start} />,
                          }
                        : undefined
                }
                toolbar={
                    <TagBulkMenu
                        tags={filters.tag}
                        total={total ?? 0}
                        loadAll={loadAll}
                        actions={bulk.actions}
                        start={bulk.start}
                    />
                }
                banner={pending.length > 0 && <PendingHosts hosts={pending} />}
                empty={<NoHosts projectID={project.id} pending={pending.length > 0} />}
            />
            {bulk.dialog}
        </>
    );
}

const hostID = (h: Host) => h.id;
const sum = (facets: HostFacet[]) => facets.reduce((n, f) => n + f.count, 0);

function NoHosts({ projectID, pending }: { projectID: string; pending: boolean }) {
    const admin = hasRole(useProjectRole(projectID), "admin");
    if (pending) {
        return (
            <StateView
                state="empty"
                icon={<Monitor />}
                title="No approved hosts yet"
                description="A host is listed here, and its agent may connect, once an admin approves it."
            />
        );
    }
    return (
        <StateView
            state="empty"
            icon={<Monitor />}
            title="No hosts yet"
            description="A host appears here once its agent enrolls into this project. Generate an install command or an enrollment token, then run the agent on the target machine."
            action={admin && <EnrollAgentButton />}
        />
    );
}
