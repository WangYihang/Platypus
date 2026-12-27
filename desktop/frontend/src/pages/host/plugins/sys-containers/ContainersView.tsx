import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Container as ContainerIcon } from "lucide-react";

import DataList from "@/components/DataList";
import DataTable from "@/components/DataTable";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import {
    type Container,
    type ContainerImage,
    type ContainerImagesPage,
    type ContainersPage,
    type HostContainers,
    type RuntimeStatus,
    getHostContainers,
    listHostContainerImages,
    listHostContainers,
    refreshHostContainers,
} from "@/lib/api";
import { counted } from "@/lib/nouns";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { type TableState, useTableState } from "@/lib/useTableState";

import { useTerminals } from "@/terminal/terminals";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import AuditFindings, { Unread } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import { RedactionNotice } from "../shared/InventoryNotice";
import { ShowFlagged, flagQuery } from "../shared/flags";
import ContainerButtons from "./ContainerButtons";
import ContainerDetails, { ImageDetails } from "./ContainerDetails";
import { RUNTIME_LABEL, containerColumns, flagLabels, imageColumns } from "./containerColumns";
import ContainerSheet from "./ContainerSheet";
import { useCollectWhenOpened } from "./useCollectWhenOpened";
import { nameOf, useContainerActions } from "./useContainerActions";
import { useT, word } from "@/i18n";
import { reasonText } from "@/lib/detailText";

const FILTERS = ["state", "flags", "runtime"] as const;
const IMAGE_FILTERS = ["use"] as const;
type Filters = TableState<(typeof FILTERS)[number]>;
type ViewProps = Pick<PluginUIProps, "projectID" | "hostID" | "active">;

// ContainersView is the stored inventory of the host's containers and
// images (#446).
export default function ContainersView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const key = qk.hostContainers(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => getHostContainers(projectID, hostID), enabled: active });
    const state = useTableState(FILTERS);
    const audit = query.data;
    useCollectWhenOpened(projectID, hostID, active, audit);
    if (!audit) return <StateView state="loading" what={t("collected:containers.what")} error={query.error} onRetry={query.refetch} />;
    const host = { projectID, hostID, active };
    const none = audit.runtimes.every((r) => r.status === "missing");
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                {...host}
                kind="containers"
                audit={audit}
                query={query}
                queryKey={key}
                collect={() => refreshHostContainers(projectID, hostID)}
                collected={(res) => t("collected:containers.collected", {
                        containers: counted(t, "container", res.containers),
                        images: counted(t, "image", res.images),
                    })}
            />
            {!audit.collected ? (
                <StateView
                    state="empty"
                    icon={<ContainerIcon />}
                    title={t("collected:containers.notYet")}
                    description={t("collected:containers.notYetWhy")}
                />
            ) : none ? (
                <StateView
                    state="empty"
                    icon={<ContainerIcon />}
                    title={t("collected:containers.noRuntime")}
                    description={t("collected:containers.noRuntimeWhy")}
                />
            ) : (
                <>
                    <AuditFindings
                        audit={audit}
                        more={(finding) => (
                            <ShowFlagged
                                finding={finding}
                                labels={flagLabels(t)}
                                noun="container"
                                show={(flag) => {
                                    state.setFilter("flags", [flag]);
                                    document.getElementById("containers-list")?.scrollIntoView({ block: "start" });
                                }}
                            />
                        )}
                    />
                    <Runtimes runtimes={audit.runtimes} />
                    <Containers {...host} audit={audit} state={state} />
                    <Images {...host} audit={audit} />
                    <Section title={t("system:shared.coverage")}>
                        <div className="grid gap-3">
                            <p className="text-text-secondary">{t("collected:containers.coverage")}</p>
                            <Unread audit={audit} of="container" />
                        </div>
                    </Section>
                </>
            )}
        </div>
    );
}

const STATUS_TONE: Record<RuntimeStatus["status"], Tone> = {
    ok: "success",
    missing: "neutral",
    stopped: "warning",
    denied: "warning",
    error: "danger",
};

// Runtimes says why the lists may lack some, so that a runtime that could
// not be asked is not taken for one without containers.
function Runtimes({ runtimes }: { runtimes: RuntimeStatus[] }) {
    const t = useT();
    return (
        <Section title={t("collected:containers.runtimes")}>
            <DataList
                items={runtimes.map((r) => {
                    return {
                        label: RUNTIME_LABEL[r.runtime] ?? r.runtime,
                        value: (
                            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                                <Badge dot tone={STATUS_TONE[r.status] ?? "neutral"}>
                                    {word("collected:containers.runtimeStatus", r.status)}
                                </Badge>
                                {r.version && <span>{r.version}</span>}
                                {r.message && (
                                    <span className="min-w-0 text-xs wrap-anywhere text-text-secondary">{reasonText(r.message)}</span>
                                )}
                            </div>
                        ),
                    };
                })}
            />
        </Section>
    );
}

function Containers({ projectID, hostID, active, audit, state }: ViewProps & { audit: HostContainers; state: Filters }) {
    const t = useT();
    const { state: states, flags, runtime } = state.filters;
    const filter = { q: state.q.trim(), state: states[0], runtime: runtime[0], ...flagQuery(flags) };
    const containers = usePagedList<Container, ContainersPage>(
        // Below the head's key, so collecting reloads all of it.
        [...qk.hostContainers(projectID, hostID), "list", filter],
        (cursor) => listHostContainers(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    const { host } = useHostContext();
    const openShell = useTerminals((s) => s.openShell);
    // The container whose log is open.
    const [shown, setShown] = useState<Container | null>(null);
    // A filter by state may take it off the list.
    const actions = useContainerActions(projectID, hostID, active, (done, now) => setShown((c) => (c?.id === done.id ? { ...c, state: now || "unknown" } : c)));
    const columns = containerColumns(t, Object.keys(audit.states).sort(), actions.acting, (c) => (
        <ContainerButtons
            container={c}
            actions={actions}
            showLogs={() => setShown(c)}
            openTerminal={() => openShell({ projectID, host, container: { id: c.id, name: nameOf(c) } })}
        />
    ));
    const first = containers.first;
    return (
        <div id="containers-list">
            <Section title={t("collected:containers.title")} aside={t("collected:containers.asOf")}>
                <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
                    <RedactionNotice
                        redaction={first?.redaction}
                        masked={first?.masked_values}
                        hidden={t("collected:containers.hidden")}
                    />
                    <DataTable<Container>
                        mode="server"
                        id="containers"
                        noun="container"
                        state={state}
                        columns={columns}
                        page={containers}
                        total={first?.total}
                        totalUnfiltered={audit.containers_total}
                        rowID={(c) => String(c.seq)}
                        search={t(first?.commands_searched ? "collected:containers.searchCommands" : "collected:containers.search")}
                        detail={(c) => <ContainerDetails container={c} />}
                        empty={
                            <StateView
                                state="empty"
                                title={t(audit.incomplete ? "collected:containers.noneRead" : "collected:containers.none")}
                            />
                        }
                    />
                </div>
            </Section>
            {shown && (
                <ContainerSheet
                    key={shown.id}
                    projectID={projectID}
                    hostID={hostID}
                    container={containers.items?.find((c) => c.id === shown.id) ?? shown}
                    actions={actions}
                    close={() => setShown(null)}
                />
            )}
            {actions.dialog}
        </div>
    );
}

function Images({ projectID, hostID, active, audit }: ViewProps & { audit: HostContainers }) {
    const t = useT();
    const columns = useMemo(() => imageColumns(t), [t]);
    // A search of its own: ?q= is the containers'.
    const state = useTableState(IMAGE_FILTERS, undefined, "image");
    const filter = { q: state.q.trim(), use: state.filters.use[0] };
    const images = usePagedList<ContainerImage, ContainerImagesPage>(
        [...qk.hostContainers(projectID, hostID), "images", filter],
        (cursor) => listHostContainerImages(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    return (
        <Section title={t("collected:containers.images")}>
            <DataTable<ContainerImage>
                mode="server"
                id="container-images"
                noun="image"
                state={state}
                columns={columns}
                page={images}
                total={images.first?.total}
                totalUnfiltered={audit.images_total}
                rowID={(i) => String(i.seq)}
                search={t("collected:containers.searchImages")}
                detail={(i) => <ImageDetails image={i} />}
                empty={
                    <StateView state="empty" title={t(audit.incomplete ? "collected:containers.noImagesRead" : "collected:containers.noImages")} />
                }
            />
        </Section>
    );
}
