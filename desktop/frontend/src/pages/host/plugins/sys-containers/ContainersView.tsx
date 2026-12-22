import { useMemo } from "react";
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
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { type TableState, useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import AuditFindings, { Unread } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import { RedactionNotice } from "../shared/InventoryNotice";
import { ShowFlagged, flagQuery } from "../shared/flags";
import ContainerDetails, { ImageDetails } from "./ContainerDetails";
import { FLAG_LABEL, IMAGE_COLUMNS, RUNTIME_LABEL, containerColumns } from "./containerColumns";

const FILTERS = ["state", "flags", "runtime"] as const;
const IMAGE_FILTERS = ["use"] as const;
type Filters = TableState<(typeof FILTERS)[number]>;
type ViewProps = Pick<PluginUIProps, "projectID" | "hostID" | "active">;

// ContainersView is the stored inventory of the host's containers and
// images (#446).
export default function ContainersView({ projectID, hostID, active }: PluginUIProps) {
    const key = qk.hostContainers(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => getHostContainers(projectID, hostID), enabled: active });
    const state = useTableState(FILTERS);
    const audit = query.data;
    if (!audit) return <StateView state="loading" what="the containers" error={query.error} onRetry={query.refetch} />;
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
                collected={(res) => `${res.containers} containers, ${res.images} images`}
            />
            {!audit.collected ? (
                <StateView
                    state="empty"
                    icon={<ContainerIcon />}
                    title="The containers were not collected yet"
                    description="They are read when the agent connects, on a schedule, and with “Collect now”. Environment variables stay on the host."
                />
            ) : none ? (
                <StateView
                    state="empty"
                    icon={<ContainerIcon />}
                    title="No container runtime on this host"
                    description="Docker, Podman and crictl were looked for in /usr/bin, /usr/local/bin and /snap/bin."
                />
            ) : (
                <>
                    <AuditFindings
                        audit={audit}
                        more={(finding) => (
                            <ShowFlagged
                                finding={finding}
                                labels={FLAG_LABEL}
                                what="containers"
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
                    <Section title="Coverage">
                        <div className="grid gap-3">
                            <p className="text-text-secondary">
                                Not listed: containers that other users run without root, those of containerd outside
                                Kubernetes, and LXC. Environment variables, health checks and the values of most labels
                                stay on the host, as they may hold secrets.
                            </p>
                            <Unread
                                warnings={audit.warnings}
                                one="container or image"
                                many="containers and images"
                                none="Every container and image that was found could be read."
                            />
                        </div>
                    </Section>
                </>
            )}
        </div>
    );
}

const STATUS: Record<RuntimeStatus["status"], { label: string; tone: Tone }> = {
    ok: { label: "Read", tone: "success" },
    missing: { label: "Not installed", tone: "neutral" },
    stopped: { label: "Does not answer", tone: "warning" },
    denied: { label: "No access", tone: "warning" },
    error: { label: "Failed", tone: "danger" },
};

// Runtimes says why the lists may lack some, so that a runtime that could
// not be asked is not taken for one without containers.
function Runtimes({ runtimes }: { runtimes: RuntimeStatus[] }) {
    return (
        <Section title="Runtimes">
            <DataList
                items={runtimes.map((r) => {
                    const { label, tone } = STATUS[r.status] ?? { label: r.status, tone: "neutral" };
                    return {
                        label: RUNTIME_LABEL[r.runtime] ?? r.runtime,
                        value: (
                            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                                <Badge dot tone={tone}>
                                    {label}
                                </Badge>
                                {r.version && <span>{r.version}</span>}
                                {r.status !== "missing" && r.message && (
                                    <span className="min-w-0 text-xs wrap-anywhere text-text-secondary">{r.message}</span>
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
    const { state: states, flags, runtime } = state.filters;
    const filter = { q: state.q.trim(), state: states[0], runtime: runtime[0], ...flagQuery(flags) };
    const containers = usePagedList<Container, ContainersPage>(
        // Below the head's key, so collecting reloads all of it.
        [...qk.hostContainers(projectID, hostID), "list", filter],
        (cursor) => listHostContainers(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    const columns = useMemo(() => containerColumns(Object.keys(audit.states).sort()), [audit.states]);
    const first = containers.first;
    return (
        <div id="containers-list">
            <Section title="Containers" aside="As of the last collection">
                <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
                    <RedactionNotice
                        redaction={first?.redaction}
                        masked={first?.masked_values}
                        hidden="Commands are hidden, and the search does not look into them"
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
                        search={first?.commands_searched ? "Search name, image, ID or command" : "Search name, image or ID"}
                        detail={(c) => <ContainerDetails container={c} />}
                        empty={
                            <StateView
                                state="empty"
                                title={audit.incomplete ? "No containers in what could be read" : "No containers"}
                            />
                        }
                    />
                </div>
            </Section>
        </div>
    );
}

function Images({ projectID, hostID, active, audit }: ViewProps & { audit: HostContainers }) {
    // A search of its own: ?q= is the containers'.
    const state = useTableState(IMAGE_FILTERS, undefined, "image");
    const filter = { q: state.q.trim(), use: state.filters.use[0] };
    const images = usePagedList<ContainerImage, ContainerImagesPage>(
        [...qk.hostContainers(projectID, hostID), "images", filter],
        (cursor) => listHostContainerImages(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    return (
        <Section title="Images">
            <DataTable<ContainerImage>
                mode="server"
                id="container-images"
                noun="image"
                state={state}
                columns={IMAGE_COLUMNS}
                page={images}
                total={images.first?.total}
                totalUnfiltered={audit.images_total}
                rowID={(i) => String(i.seq)}
                search="Search tag or ID"
                detail={(i) => <ImageDetails image={i} />}
                empty={
                    <StateView state="empty" title={audit.incomplete ? "No images in what could be read" : "No images"} />
                }
            />
        </Section>
    );
}
