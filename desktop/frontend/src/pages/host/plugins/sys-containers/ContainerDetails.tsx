import DataList, { type DataListItem } from "@/components/DataList";
import type { Container, ContainerImage } from "@/lib/api";

import { Lines, list, text } from "../shared/details";
import HiddenValue from "../shared/HiddenValue";
import { portLabel } from "./containerColumns";
import { locale, type T, useT } from "@/i18n";

const time = (label: string, at: string) => text(label, at && new Date(at).toLocaleString(locale()));

const cut = (t: T): DataListItem => ({ label: t("collected:containers.cut"), value: t("collected:containers.cutWhy") });

// ContainerDetails are what a row has no room for.
export default function ContainerDetails({ container: c }: { container: Container }) {
    const t = useT();
    const mount = (path: string, writable: boolean) => (writable ? path : t("collected:containers.readOnlyMount", { path }));
    return (
        <DataList
            items={[
                { label: t("collected:containers.command"), value: <Lines lines={[<HiddenValue key="c" value={c.command} />]} /> },
                ...list(t("collected:containers.mounts"), (c.mounts ?? []).map((m) => mount(`${m.source || m.kind} → ${m.destination}`, m.writable))),
                ...list(t("collected:containers.ports"), (c.ports ?? []).map(portLabel)),
                ...text(t("collected:containers.networks"), c.networks?.join(", ")),
                ...text(t("collected:containers.restart"), c.restart),
                { label: t("collected:facts.user"), value: c.user || t("collected:containers.defaultUser") },
                ...list(t("collected:containers.fromHost"), (c.host_namespaces ?? []).map((name) => t("collected:containers.namespace", { name }))),
                ...text(t("collected:containers.capAdd"), c.cap_add?.join(", ")),
                ...text(t("collected:containers.capDrop"), c.cap_drop?.join(", ")),
                ...list(t("collected:containers.securityOptions"), c.security),
                ...list(t("collected:containers.devices"), c.devices),
                { label: t("collected:containers.rootfs"), value: t(c.read_only_rootfs ? "collected:containers.readOnly" : "collected:containers.writable") },
                ...list(t("collected:containers.labels"), (c.labels ?? []).map((l) => (l.value === undefined ? l.name : `${l.name}=${l.value}`))),
                ...time(t("collected:containers.created"), c.created),
                ...time(t("collected:facts.started"), c.started),
                ...time(t("collected:containers.stopped"), c.state === "running" ? "" : c.finished),
                ...list("ID", [c.id]),
                ...list(t("collected:containers.imageID"), c.image_id ? [c.image_id] : null),
                ...(c.truncated ? [cut(t)] : []),
            ]}
        />
    );
}

export function ImageDetails({ image: i }: { image: ContainerImage }) {
    const t = useT();
    return (
        <DataList
            items={[
                ...list(t("collected:containers.tags"), i.tags),
                ...list(t("collected:containers.digests"), i.digests),
                ...list("ID", [i.id]),
                ...time(t("collected:containers.built"), i.created),
                ...(i.truncated ? [cut(t)] : []),
            ]}
        />
    );
}
