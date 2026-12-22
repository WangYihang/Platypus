import type { ReactNode } from "react";

import DataList, { type DataListItem } from "@/components/DataList";
import type { Container, ContainerImage } from "@/lib/api";

import HiddenValue from "../shared/HiddenValue";
import { portLabel } from "./containerColumns";

function Lines({ lines }: { lines: readonly ReactNode[] }) {
    return (
        <ul className="grid gap-1 font-mono text-xs wrap-anywhere">
            {lines.map((line, i) => (
                <li key={i}>{line}</li>
            ))}
        </ul>
    );
}

// list is an item for a list, left out when it is empty.
const list = (label: string, lines: readonly ReactNode[] | null): DataListItem[] =>
    lines?.length ? [{ label, value: <Lines lines={lines} /> }] : [];

const text = (label: string, value: ReactNode): DataListItem[] => (value ? [{ label, value }] : []);

const time = (label: string, at: string) => text(label, at && new Date(at).toLocaleString());

const CUT: DataListItem = { label: "Cut", value: "A text or a list was too long to collect in full." };

// ContainerDetails are what a row has no room for.
export default function ContainerDetails({ container: c }: { container: Container }) {
    return (
        <DataList
            items={[
                { label: "Command", value: <Lines lines={[<HiddenValue key="c" value={c.command} />]} /> },
                ...list("Mounts", (c.mounts ?? []).map((m) => `${m.source || m.kind} → ${m.destination}${m.writable ? "" : " (read-only)"}`)),
                ...list("Ports", (c.ports ?? []).map(portLabel)),
                ...text("Networks", c.networks?.join(", ")),
                ...text("Restart", c.restart),
                { label: "User", value: c.user || "The image's default" },
                ...list("From the host", (c.host_namespaces ?? []).map((n) => `${n} namespace`)),
                ...text("Added capabilities", c.cap_add?.join(", ")),
                ...text("Dropped capabilities", c.cap_drop?.join(", ")),
                ...list("Security options", c.security),
                ...list("Devices", c.devices),
                { label: "Root file system", value: c.read_only_rootfs ? "Read-only" : "Writable" },
                ...list("Labels", (c.labels ?? []).map((l) => (l.value === undefined ? l.name : `${l.name}=${l.value}`))),
                ...time("Created", c.created),
                ...time("Started", c.started),
                ...time("Stopped", c.state === "running" ? "" : c.finished),
                ...list("ID", [c.id]),
                ...list("Image ID", c.image_id ? [c.image_id] : null),
                ...(c.truncated ? [CUT] : []),
            ]}
        />
    );
}

export function ImageDetails({ image: i }: { image: ContainerImage }) {
    return (
        <DataList
            items={[
                ...list("Tags", i.tags),
                ...list("Digests", i.digests),
                ...list("ID", [i.id]),
                ...time("Built", i.created),
                ...(i.truncated ? [CUT] : []),
            ]}
        />
    );
}
