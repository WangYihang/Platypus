import type { ReactNode } from "react";

import Ago from "@/components/Ago";
import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import type { Container, ContainerImage, ContainerRuntime } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { counted } from "@/lib/nouns";
import { ago, fromNow } from "@/lib/time";
import { useTick } from "@/lib/useTick";

import { ActingState, type ActingNow } from "../shared/acting";
import { filterOptions, flagsColumn } from "../shared/flags";
import { locale, type T, translated, useT } from "@/i18n";

export const RUNTIME_LABEL: Record<ContainerRuntime, string> = {
    docker: "Docker",
    podman: "Podman",
    cri: "Kubernetes (CRI)",
};

// The rules about containers, in the order of internal/hostfacts/containers/rules.go.
const FLAGS = [
    "privileged", "runtime_socket", "sensitive_mount", "dangerous_capability", "host_pid",
    "host_network", "confinement_off", "host_device", "host_ipc", "net_admin",
] as const;
export const flagLabels = (t: T): Record<string, string> =>
    Object.fromEntries(FLAGS.map((f) => [f, t(`collected:containers.flags.${f}`)]));

const STATE_TONE: Record<string, Tone> = { running: "success", paused: "warning", restarting: "warning", dead: "danger" };

type Ports = NonNullable<Container["ports"]>;

export const portLabel = (p: Ports[number]) => {
    const inside = `${p.container_port}/${p.protocol || "tcp"}`;
    const address = p.host_ip.includes(":") ? `[${p.host_ip}]` : p.host_ip;
    return p.host_port ? `${address ? `${address}:` : ""}${p.host_port} → ${inside}` : inside;
};

const secondary = "text-text-secondary";
const None = () => <span className="text-text-muted max-md:hidden">{useT()("collected:facts.none")}</span>;

const runtimeColumn = (t: T) => ({
    id: "runtime",
    header: t("collected:containers.runtime"),
    className: secondary,
    cell: (r: { runtime: ContainerRuntime }) => RUNTIME_LABEL[r.runtime] ?? r.runtime,
});

/** The state in a word, and since when; or what is being done to it. */
export function ContainerState({ container: c, acting }: { container: Container; acting?: ActingNow }) {
    useTick();
    if (acting) return <ActingState {...acting} />;
    const running = c.state === "running";
    const since = running ? c.started : c.finished;
    return (
        <span className="inline-flex flex-wrap items-baseline gap-x-2">
            <Badge dot tone={STATE_TONE[c.state] ?? "neutral"}>
                {stateWord(c.state || "unknown")}
            </Badge>
            {since && (
                <span className="text-xs text-text-secondary" title={new Date(since).toLocaleString(locale())}>
                    {running ? ago(since) : fromNow(since)}
                </span>
            )}
        </span>
    );
}

const COMPOSE = "com.docker.compose.";

/** "shop / web" for a service of a Compose project. */
export const composeName = (c: Container) =>
    ["project", "service"].flatMap((part) => c.labels?.find((l) => l.name === COMPOSE + part)?.value || []).join(" / ");

const stateWord = (state: string) => translated("collected:containers.states", state, state);
const when = (at: string) => <span title={new Date(at).toLocaleString(locale())}><Ago at={at} /></span>;

export function containerColumns(t: T, states: readonly string[], acting: (id: string) => ActingNow | undefined, buttons: (c: Container) => ReactNode): ServerColumn<Container>[] {
    return [
        {
            id: "name",
            header: t("collected:containers.name"),
            primary: true,
            cell: (c) => (
                <div className="min-w-40">
                    <div className="wrap-anywhere">{c.name || c.id.slice(0, 12)}</div>
                    {[c.pod, composeName(c)].map(
                        (of, i) => of && <div key={i} className="text-xs font-normal wrap-anywhere text-text-muted">{of}</div>,
                    )}
                </div>
            ),
        },
        {
            id: "state",
            header: t("collected:containers.state"),
            phone: "right",
            filter: { single: true, options: states.map((value) => ({ value, label: stateWord(value) })) },
            cell: (c) => <ContainerState container={c} acting={acting(c.id)} />,
        },
        {
            id: "image",
            header: t("collected:containers.image"),
            phone: "below",
            className: `min-w-48 whitespace-normal ${secondary}`,
            cell: (c) => <span className="font-mono text-xs wrap-anywhere">{c.image || "—"}</span>,
        },
        {
            id: "ports",
            header: t("collected:containers.publishedPorts"),
            phone: "below",
            className: `min-w-36 whitespace-normal ${secondary}`,
            cell: (c) => <PublishedPorts ports={(c.ports ?? []).filter((p) => p.host_port)} />,
        },
        flagsColumn<Container>(flagLabels(t)),
        {
            id: "started",
            header: t("collected:facts.started"),
            hidden: true,
            className: secondary,
            cell: (c) => (c.started ? when(c.started) : t("collected:containers.neverStarted")),
        },
        { ...runtimeColumn(t), phone: "left", filter: { single: true, options: filterOptions(RUNTIME_LABEL) } },
        { id: "actions", header: t("collected:containers.actions.title"), actions: true, phone: "below", cell: buttons },
    ];
}

function PublishedPorts({ ports }: { ports: Ports }) {
    const t = useT();
    if (ports.length === 0) return <None />;
    return (
        <div className="font-mono text-xs">
            {ports.slice(0, 3).map((p, i) => (
                <div key={i}>{portLabel(p)}</div>
            ))}
            {ports.length > 3 && <div className="font-sans text-text-muted">{t("collected:facts.more", { n: ports.length - 3 })}</div>}
        </div>
    );
}

export const imageColumns = (t: T): ServerColumn<ContainerImage>[] => [
    {
        id: "tags",
        header: t("collected:containers.image"),
        primary: true,
        cell: ({ tags, id }) => (
            <div className="min-w-48 font-mono text-xs wrap-anywhere">
                {tags?.length ? tags[0] : <span className="font-sans text-text-muted">{t("collected:containers.noTag")}</span>}
                <div className="font-normal text-text-muted">
                    {id.slice(0, 12)}
                    {tags && tags.length > 1 && ` ${t("collected:containers.moreTags", { count: tags.length - 1 })}`}
                </div>
            </div>
        ),
    },
    {
        id: "use",
        header: t("collected:containers.usedBy"),
        phone: "right",
        className: secondary,
        filter: {
            chip: t("collected:containers.use"),
            single: true,
            options: [
                { value: "used", label: t("collected:containers.used") },
                { value: "unused", label: t("collected:containers.unused") },
                { value: "dangling", label: t("collected:containers.dangling") },
            ],
        },
        cell: ({ containers: n }) => (n ? counted(t, "container", n, n) : <span className="text-text-muted">{t("collected:containers.notUsed")}</span>),
    },
    { id: "size", header: t("collected:facts.size"), phone: "below", className: `tabular-nums ${secondary}`, cell: (i) => formatBytes(i.size) },
    {
        id: "created",
        header: t("collected:containers.built"),
        className: secondary,
        cell: (i) => (i.created ? when(i.created) : t("collected:facts.notReported")),
    },
    { ...runtimeColumn(t), phone: "left" },
];
