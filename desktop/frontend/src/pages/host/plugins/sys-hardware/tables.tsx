import { type ReactNode, useMemo } from "react";

import DataList from "@/components/DataList";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import UsageBar from "@/components/UsageBar";
import { Badge } from "@/components/ui/badge";
import {
    type AuditPage,
    type BlockDevice,
    type DiskArray,
    type HardwarePart,
    type HardwareType,
    type HostAudit,
    hostHardware,
    type KernelModule,
    type MemoryModule,
} from "@/lib/api";
import { type T, t, useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";
import { palette } from "@/layout/theme";
import { formatBytes } from "@/lib/format";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE, type TableState, useTableState } from "@/lib/useTableState";

import type { PluginUIProps } from "../registry";
import { list, text } from "../shared/details";
import { flagQuery, flagsColumn } from "../shared/flags";
import HiddenValue from "../shared/HiddenValue";
import { arrayFlags, arrayKind, degrees, type Device, diskFlags, MODULE_FLAGS, toDevice, words } from "./parts";
import { HealthCell, healthItems, wear } from "./Smart";

type TableProps = Pick<PluginUIProps, "projectID" | "hostID" | "active"> & Pick<HostAudit, "types">;

type Flagged<T> = T & Pick<HardwarePart, "flags">;

interface PartTable<T extends object> {
    id: string;
    title: string;
    aside?: string;
    noun: string;
    /** The types of parts that are rows. */
    of: readonly HardwareType[];
    row: (part: HardwarePart) => T;
    rowID: (row: T) => string;
    columns: readonly ServerColumn<T>[];
    detail: (row: T) => ReactNode;
    state?: TableState;
    search?: string;
    /** What the filters of the state ask for. */
    filter?: { type?: readonly HardwareType[]; flag?: string; flagged?: boolean };
}

// PartTable lists the parts of some types. Without any it is left out.
function PartTable<T extends object>({ projectID, hostID, active, types, state = FIXED_TABLE, ...of }: TableProps & PartTable<T>) {
    const total = of.of.reduce((n, t) => n + (types[t] ?? 0), 0);
    const filter = { type: of.of, q: state.q.trim(), ...of.filter };
    const page = usePagedList<T, AuditPage<T>>(
        // Below the head's key, so collecting reloads both.
        [...qk.hostHardware(projectID, hostID), "items", filter],
        async (cursor) => {
            const got = await hostHardware.list(projectID, hostID, filter, cursor);
            return { ...got, items: got.items.map(of.row) };
        },
        { enabled: active && total > 0, keepPrevious: true },
    );
    if (total === 0) return null;
    return (
        <Section title={of.title} aside={of.aside}>
            <DataTable<T>
                mode="server"
                id={of.id}
                noun={of.noun}
                state={state}
                columns={of.columns}
                page={page}
                total={page.first?.total}
                totalUnfiltered={total}
                rowID={of.rowID}
                search={of.search}
                detail={of.detail}
                empty={<StateView state="empty" title={`No ${of.title.toLowerCase()}`} />}
            />
        </Section>
    );
}

const secondary = "text-text-secondary";
const mono = (s?: string) => <span className="font-mono wrap-anywhere">{s}</span>;
const hidden = (label: string, v?: string) =>
    text(label, v && <HiddenValue value={v} why="Seeing it needs inventory:secrets" />);

// ---------- memory modules ----------

const DIMM_COLUMNS: ServerColumn<MemoryModule>[] = [
    { id: "slot", header: "Slot", primary: true, cell: (d) => mono(words(d.bank, d.locator) ?? "Not named") },
    {
        id: "size",
        header: "Size",
        phone: "beside",
        cell: (d) => (d.size_bytes ? formatBytes(d.size_bytes) : <span className="text-text-muted">Empty</span>),
    },
    { id: "kind", header: "Kind", phone: "left", className: secondary, cell: (d) => d.kind },
    { id: "speed", header: "Speed", phone: "right", className: secondary, cell: (d) => d.speed_mts && `${d.speed_mts} MT/s` },
    { id: "part", header: "Part", className: secondary, cell: (d) => words(d.manufacturer, d.part_number) },
];

export const MemoryModules = (props: TableProps) => (
    <PartTable<MemoryModule>
        {...props}
        id="hardware-dimms"
        title="Memory modules"
        noun="slot"
        of={["dimm"]}
        row={(p) => p.dimm!}
        rowID={(d) => `${d.bank} ${d.locator}`}
        columns={DIMM_COLUMNS}
        detail={(d) => (
            <DataList
                items={[
                    { label: "Part", value: words(d.manufacturer, d.part_number) ?? "Not known" },
                    ...hidden("Serial number", d.serial),
                ]}
            />
        )}
    />
);

// ---------- arrays ----------

const arrayColumns = (t: T): ServerColumn<Flagged<DiskArray>>[] => [
    { id: "name", header: t("hardware:array.name"), primary: true, cell: (a) => mono(a.name) },
    { id: "kind", header: t("hardware:array.kind"), phone: "left", className: secondary, cell: arrayKind },
    { id: "state", header: t("hardware:array.state"), phone: "beside", className: secondary, cell: (a) => a.state },
    {
        id: "devices",
        header: t("hardware:array.disks"),
        phone: "right",
        className: secondary,
        cell: ({ missing, devices }) =>
            missing ? (
                <Badge tone="danger">
                    {devices ? t("hardware:array.missing", { missing, devices }) : t("hardware:array.missingUnknown", { missing })}
                </Badge>
            ) : (
                devices
            ),
    },
    { id: "action", header: t("hardware:array.now"), className: secondary, cell: (a) => a.action && <Progress array={a} action={a.action} /> },
    { ...flagsColumn<Flagged<DiskArray>>(arrayFlags()), filter: undefined },
];

function Progress({ array: a, action: code }: { array: DiskArray; action: string }) {
    const action = word("hardware:array.action", code);
    return (
        <span className="flex flex-wrap items-center gap-2">
            {action}
            {a.progress_percent !== undefined && (
                <UsageBar value={a.progress_percent} color={palette.info} label={t("hardware:array.progress", { action, name: a.name })} />
            )}
        </span>
    );
}

const member = (m: NonNullable<DiskArray["members"]>[number]) =>
    words(m.name, m.state && word("hardware:array.member", m.state), m.errors && t("hardware:array.errors", { count: m.errors }));

export function ArrayTable(props: TableProps) {
    const t = useT();
    const columns = useMemo(() => arrayColumns(t), [t]);
    return (
        <PartTable<Flagged<DiskArray>>
            {...props}
            id="hardware-arrays"
            title={t("hardware:arrays.title")}
            aside={t("hardware:arrays.about")}
            noun="array"
            of={["array"]}
            row={(p) => ({ ...p.array!, flags: p.flags })}
            rowID={(a) => `${a.kind} ${a.uuid ?? a.name}`}
            columns={columns}
            detail={(a) => (
                <DataList
                    items={[
                        ...list(t("hardware:array.disks"), a.members?.map(member) ?? null),
                        ...text(t("hardware:array.mismatches"), a.mismatches),
                        ...text("UUID", a.uuid && mono(a.uuid)),
                        ...text(
                            t("hardware:array.disks"),
                            a.kind === "zfs" && <Trans k="hardware:array.onlyState" parts={{ command: <span className="font-mono" /> }} />,
                        ),
                    ]}
                />
            )}
        />
    );
}

// ---------- disks ----------

const DISK_KIND: Record<string, string> = {
    disk: "Disk",
    raid: "RAID",
    mapper: "Mapped",
    loop: "Loop",
    virtual: "Virtual",
};

const diskKind = (d: BlockDevice) => words(DISK_KIND[d.kind] ?? d.kind, d.raid_level && `(${d.raid_level})`);

const diskColumns = (t: T): ServerColumn<Flagged<BlockDevice>>[] => [
    { id: "name", header: "Device", primary: true, cell: (d) => mono(d.name) },
    { id: "model", header: "Model", phone: "left", className: secondary, cell: (d) => words(d.vendor, d.model) ?? d.mapped_name },
    { id: "kind", header: "Kind", className: secondary, cell: diskKind },
    { id: "size", header: "Size", phone: "right", className: secondary, cell: (d) => formatBytes(d.size_bytes) },
    { id: "health", header: t("hardware:disk.health"), phone: "beside", cell: (d) => <HealthCell health={d.health} /> },
    { id: "temperature", header: t("hardware:disk.temperature"), className: secondary, cell: (d) => degrees(d.health) },
    { id: "wear", header: t("hardware:disk.wear"), className: secondary, cell: (d) => wear(d.health) },
    { ...flagsColumn<Flagged<BlockDevice>>(diskFlags()), filter: undefined },
];

export function DiskTable(props: TableProps) {
    const t = useT();
    const columns = useMemo(() => diskColumns(t), [t]);
    return (
        <PartTable<Flagged<BlockDevice>>
            {...props}
            id="hardware-disks"
            title="Block devices"
            aside="Space is under Disks"
            noun="device"
            of={["disk"]}
            row={(p) => ({ ...p.disk!, flags: p.flags })}
            rowID={(d) => d.name}
            columns={columns}
            detail={(d) => (
                <DataList
                    items={[
                        { label: "Kind", value: diskKind(d) },
                        ...text("Mapped as", d.mapped_name && mono(d.mapped_name)),
                        ...text("State", d.state),
                        ...text("Missing disks", d.raid_missing),
                        ...healthItems(d.health),
                        ...text(
                            "Properties",
                            [d.removable && "removable", d.read_only && "read-only", d.rotational && "rotates, as far as the kernel knows"]
                                .filter(Boolean)
                                .join(", "),
                        ),
                        ...hidden("Serial number", d.serial),
                        ...list("Partitions", d.partitions?.map((p) => `${p.name}  ${formatBytes(p.size_bytes)}`) ?? null),
                    ]}
                />
            )}
        />
    );
}

// ---------- devices ----------

const BUSES: readonly HardwareType[] = ["pci", "usb"];
const DEVICE_FILTERS = ["bus"] as const;

const DEVICE_COLUMNS: ServerColumn<Device>[] = [
    { id: "name", header: "Device", primary: true, className: "whitespace-normal", cell: (d) => d.name },
    { id: "class", header: "Class", phone: "left", className: `whitespace-normal ${secondary}`, cell: (d) => d.class },
    {
        id: "bus",
        header: "Bus",
        phone: "beside",
        className: secondary,
        filter: { single: true, options: BUSES.map((b) => ({ value: b, label: b.toUpperCase() })) },
        cell: (d) => d.bus,
    },
    { id: "driver", header: "Driver", className: secondary, cell: (d) => (d.driver ? mono(d.driver) : undefined) },
    { id: "address", header: "Address", phone: "right", className: secondary, cell: (d) => mono(d.address) },
];

export function DeviceTable(props: TableProps) {
    const state = useTableState(DEVICE_FILTERS, undefined, "device");
    const bus = BUSES.filter((b) => state.filters.bus.includes(b));
    return (
        <PartTable<Device>
            {...props}
            id="hardware-devices"
            title="Devices"
            noun="device"
            of={BUSES}
            row={toDevice}
            rowID={(d) => `${d.bus} ${d.address}`}
            columns={DEVICE_COLUMNS}
            state={state}
            filter={bus.length > 0 ? { type: bus } : undefined}
            detail={(d) => (
                <DataList
                    items={[
                        { label: "IDs", value: mono(words(d.ids, d.pci?.subsystem_id && `(${d.pci.subsystem_id})`)) },
                        ...text("Speed", d.usb?.speed_mbps && `${d.usb.speed_mbps} Mbit/s`),
                        ...hidden("Serial number", d.usb?.serial),
                        ...text("Driver", d.driver && mono(d.driver)),
                    ]}
                />
            )}
        />
    );
}

// ---------- kernel modules ----------

export const MODULE_FILTERS = ["flags"] as const;

const MODULE_COLUMNS: ServerColumn<Flagged<KernelModule>>[] = [
    { id: "name", header: "Module", primary: true, cell: (m) => mono(m.name) },
    { id: "size", header: "Size", phone: "right", className: secondary, cell: (m) => formatBytes(m.size_bytes) },
    {
        id: "used",
        header: "Used by",
        phone: "left",
        className: `font-mono text-xs whitespace-normal ${secondary}`,
        cell: (m) => m.used_by?.join(", "),
    },
    { id: "parameters", header: "Parameters", className: secondary, cell: (m) => m.parameters?.length },
    flagsColumn<Flagged<KernelModule>>(MODULE_FLAGS),
];

const TAINT_LETTERS: Record<string, string> = {
    P: "Proprietary",
    O: "Built outside the kernel",
    E: "Without a valid signature",
    C: "Still in staging",
    F: "Loaded by force",
};

function ModuleDetails({ module: m }: { module: KernelModule }) {
    const marks = (m.taints ?? "").split("").flatMap((c) => TAINT_LETTERS[c] ?? []).join(", ");
    return (
        <DataList
            items={[
                { label: "Used by", value: m.used_by?.length ? mono(m.used_by.join(", ")) : "No other module" },
                ...text("Marks", marks),
                {
                    label: "Parameters",
                    value: m.parameters?.length ? (
                        <ul className="grid gap-1 text-xs">
                            {m.parameters.map((p) => (
                                <li key={p.name}>
                                    {mono(`${p.name} = `)}
                                    {p.withheld ? (
                                        <Badge title="Its name is like that of a password, so the value never left the host">Not collected</Badge>
                                    ) : (
                                        <HiddenValue value={p.value ?? ""} />
                                    )}
                                </li>
                            ))}
                            {m.truncated && <li>and more</li>}
                        </ul>
                    ) : (
                        "None that can be read"
                    ),
                },
            ]}
        />
    );
}

export const ModuleTable = ({ state, ...props }: TableProps & { state: TableState<(typeof MODULE_FILTERS)[number]> }) => (
    <PartTable<Flagged<KernelModule>>
        {...props}
        id="hardware-modules"
        title="Loaded modules"
        noun="module"
        of={["module"]}
        row={(p) => ({ ...p.module!, flags: p.flags })}
        rowID={(m) => m.name}
        columns={MODULE_COLUMNS}
        state={state}
        search="Search module"
        filter={flagQuery(state.filters.flags)}
        detail={(m) => <ModuleDetails module={m} />}
    />
);
