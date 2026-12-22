import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import type { Container, ContainerImage, ContainerRuntime } from "@/lib/api";
import { formatBytes } from "@/lib/format";

import { filterOptions, flagsColumn } from "../shared/flags";

export const RUNTIME_LABEL: Record<ContainerRuntime, string> = {
    docker: "Docker",
    podman: "Podman",
    cri: "Kubernetes (CRI)",
};

// The rules about containers, in the order of internal/containers/rules.go.
export const FLAG_LABEL: Record<string, string> = {
    privileged: "Privileged",
    runtime_socket: "Runtime socket",
    sensitive_mount: "Sensitive mount",
    dangerous_capability: "Dangerous capability",
    host_pid: "Host processes",
    host_network: "Host network",
    confinement_off: "Not confined",
    host_device: "Host device",
    host_ipc: "Host IPC",
    net_admin: "NET_ADMIN",
};

const STATE_TONE: Record<string, Tone> = { running: "success", paused: "warning", restarting: "warning", dead: "danger" };

type Ports = NonNullable<Container["ports"]>;

export const portLabel = (p: Ports[number]) => {
    const inside = `${p.container_port}/${p.protocol || "tcp"}`;
    const address = p.host_ip.includes(":") ? `[${p.host_ip}]` : p.host_ip;
    return p.host_port ? `${address ? `${address}:` : ""}${p.host_port} → ${inside}` : inside;
};

const secondary = "text-text-secondary";
const None = () => <span className="text-text-muted max-md:hidden">None</span>;

const runtime = {
    id: "runtime",
    header: "Runtime",
    className: secondary,
    cell: (r: { runtime: ContainerRuntime }) => RUNTIME_LABEL[r.runtime] ?? r.runtime,
};

export function containerColumns(states: readonly string[]): ServerColumn<Container>[] {
    return [
        {
            id: "name",
            header: "Name",
            primary: true,
            cell: (c) => (
                <div className="min-w-40">
                    <div className="wrap-anywhere">{c.name || c.id.slice(0, 12)}</div>
                    {c.pod && <div className="text-xs font-normal wrap-anywhere text-text-muted">{c.pod}</div>}
                </div>
            ),
        },
        {
            id: "state",
            header: "State",
            phone: "right",
            filter: { single: true, options: states.map((value) => ({ value })) },
            cell: (c) => (
                <Badge dot tone={STATE_TONE[c.state] ?? "neutral"}>
                    {c.state || "unknown"}
                </Badge>
            ),
        },
        {
            id: "image",
            header: "Image",
            phone: "below",
            className: `min-w-48 whitespace-normal ${secondary}`,
            cell: (c) => <span className="font-mono text-xs wrap-anywhere">{c.image || "—"}</span>,
        },
        {
            id: "ports",
            header: "Published ports",
            phone: "below",
            className: `min-w-36 whitespace-normal ${secondary}`,
            cell: (c) => <PublishedPorts ports={(c.ports ?? []).filter((p) => p.host_port)} />,
        },
        flagsColumn<Container>(FLAG_LABEL),
        {
            id: "started",
            header: "Started",
            className: secondary,
            cell: (c) => (c.started ? <span title={new Date(c.started).toLocaleString()}><Ago at={c.started} /></span> : "Never"),
        },
        { ...runtime, phone: "left", filter: { single: true, options: filterOptions(RUNTIME_LABEL) } },
    ];
}

function PublishedPorts({ ports }: { ports: Ports }) {
    if (ports.length === 0) return <None />;
    return (
        <div className="font-mono text-xs">
            {ports.slice(0, 3).map((p, i) => (
                <div key={i}>{portLabel(p)}</div>
            ))}
            {ports.length > 3 && <div className="font-sans text-text-muted">and {ports.length - 3} more</div>}
        </div>
    );
}

export const IMAGE_COLUMNS: ServerColumn<ContainerImage>[] = [
    {
        id: "tags",
        header: "Image",
        primary: true,
        cell: ({ tags, id }) => (
            <div className="min-w-48 font-mono text-xs wrap-anywhere">
                {tags?.length ? tags[0] : <span className="font-sans text-text-muted">No tag</span>}
                <div className="font-normal text-text-muted">
                    {id.slice(0, 12)}
                    {tags && tags.length > 1 && ` and ${tags.length - 1} more ${tags.length === 2 ? "tag" : "tags"}`}
                </div>
            </div>
        ),
    },
    {
        id: "use",
        header: "Used by",
        phone: "right",
        className: secondary,
        filter: {
            chip: "Use",
            single: true,
            options: [
                { value: "used", label: "In use" },
                { value: "unused", label: "Not in use" },
                { value: "dangling", label: "Not in use, no tag" },
            ],
        },
        cell: ({ containers: n }) => (n ? `${n} ${n === 1 ? "container" : "containers"}` : <span className="text-text-muted">Nothing</span>),
    },
    { id: "size", header: "Size", phone: "below", className: `tabular-nums ${secondary}`, cell: (i) => formatBytes(i.size) },
    {
        id: "created",
        header: "Built",
        className: secondary,
        cell: (i) => (i.created ? <span title={new Date(i.created).toLocaleString()}><Ago at={i.created} /></span> : "Not reported"),
    },
    { ...runtime, phone: "left" },
];
