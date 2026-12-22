import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import type { CompleteColumn } from "@/components/DataTable";
import { field } from "@/components/tableField";
import type { Exposure, Listener, ListenerOwner } from "@/lib/api";

const EXPOSURE_LABEL: Record<Exposure, string> = {
    loopback: "This host only",
    any: "All addresses",
    address: "One address",
};

const unique = (values: readonly (string | undefined)[]) => [...new Set(values.filter((v) => v !== undefined && v !== ""))] as string[];

// What a login session started runs in a scope of its own.
const SESSION = /^session-.+\.scope$/;
export const unitLabel = (unit?: string) => (unit && SESSION.test(unit) ? "Login session" : unit);
export const containerLabel = (o: ListenerOwner) => o.container_name || o.container_id?.slice(0, 12);

const units = (l: Listener) => unique(l.owners.map((o) => unitLabel(o.unit)));
const containers = (l: Listener) => unique(l.owners.map(containerLabel));

// ToView leads to a list of the same host, searched for one name.
function ToView({ view, name }: { view: string; name: string }) {
    return (
        <Link
            to={`../${view}?q=${encodeURIComponent(name)}`}
            relative="path"
            className="font-mono text-xs underline underline-offset-2 hover:text-text-primary"
            onClick={(e) => e.stopPropagation()}
        >
            {name}
        </Link>
    );
}

const lines = (cells: ReactNode[]) => (cells.length ? <div className="grid justify-items-start gap-1">{cells}</div> : "—");

const protocolLabel = (l: Listener) => l.protocol.toUpperCase() + (l.client_port ? " client" : "");

/** Where a host listens: all that is known without owners. */
export const ADDRESS_COLUMNS: readonly CompleteColumn<Listener>[] = [
    field("port", "Port", { primary: true, mono: true }),
    field("protocol", "Protocol", { filter: true, phone: "beside", text: protocolLabel }),
    field("address", "Address", { mono: true, phone: "left" }),
    field("exposure", "Reachable on", { filter: true, phone: "right", text: (l) => EXPOSURE_LABEL[l.exposure] ?? l.exposure }),
];

export const LISTENER_COLUMNS: readonly CompleteColumn<Listener>[] = [
    ...ADDRESS_COLUMNS,
    {
        id: "process",
        header: "Process",
        phone: "below",
        sort: (l) => l.owners[0]?.name,
        search: (l) => l.owners.flatMap((o) => [o.name, String(o.pid), o.exe, o.command]).join(" "),
        cell: (l) => <Process listener={l} />,
    },
    field("user", "User", { mono: true, filter: true }),
    {
        id: "service",
        header: "Service",
        className: "text-text-secondary",
        sort: (l) => units(l)[0],
        search: (l) => units(l).join(" "),
        cell: (l) => lines(units(l).map((u) => (u.endsWith(".service") ? <ToView key={u} view="services" name={u} /> : <span key={u}>{u}</span>))),
    },
    {
        id: "container",
        header: "Container",
        className: "text-text-secondary",
        sort: (l) => containers(l)[0],
        search: (l) => containers(l).join(" "),
        cell: (l) => lines(containers(l).map((c) => <ToView key={c} view="containers" name={c} />)),
    },
];

function Process({ listener: { owners } }: { listener: Listener }) {
    const [first, ...others] = owners;
    if (!first) return <span className="text-text-muted">Not found</span>;
    return (
        <div className="grid max-w-96 font-mono text-xs" title={first.command || first.name}>
            <span>
                {first.name} <span className="text-text-muted">{first.pid}</span>
                {others.length > 0 && <span className="text-text-muted"> and {others.length} more</span>}
            </span>
            {first.command && first.command !== first.name && <span className="truncate text-text-secondary">{first.command}</span>}
        </div>
    );
}
