import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import { ToAutostart } from "../sys-autostart/ToAutostart";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import type { RowAction } from "../shared/RowActions";

interface Unit {
    name: string;
    load: string;
    active: string;
    sub: string;
    description: string;
}

interface ListUnitsResponse extends PluginAnswer {
    units?: Unit[];
}

const STATE_TONE: Record<string, Tone> = {
    active: "success",
    failed: "danger",
    activating: "warning",
    deactivating: "warning",
};

const COLUMNS: readonly CompleteColumn<Unit>[] = [
    field("name", "Service", { primary: true, mono: true }),
    field("active", "State", {
        filter: true,
        phone: "left",
        cell: (u) => <Badge tone={STATE_TONE[u.active] ?? "neutral"}>{u.active}</Badge>,
    }),
    field("load", "Load", { filter: true, hidden: true }),
    field("sub", "Sub", { phone: "right" }),
    field("description", "Description", { cut: true }),
];

const act = (action: string) => ({ method: "unit_action", args: (u: Unit) => ({ name: u.name, action }) });

const ACTIONS: readonly RowAction<Unit>[] = [
    {
        id: "restart",
        label: "Restart",
        ...act("restart"),
        confirm: (u) => `Restart ${u.name}? In-flight requests on this unit will be interrupted.`,
    },
    { id: "start", label: "Start", ...act("start") },
    { id: "stop", label: "Stop", ...act("stop"), confirm: (u) => `Stop ${u.name}?`, danger: true },
    { id: "enable", label: "Enable on boot", ...act("enable") },
    { id: "disable", label: "Disable on boot", ...act("disable"), danger: true },
];

const BY_NAME = { id: "name", desc: false };
const name = (u: Unit) => u.name;
const SERVICES = () => ({ unit_type: "service" });

export function SystemdServices(plugin: PluginUIProps) {
    return (
        <PluginTable<ListUnitsResponse, Unit>
            plugin={plugin}
            method="list_units"
            id="services"
            noun="service"
            request={SERVICES}
            paged
            rowsFrom={(r) => r.units}
            rowID={name}
            columns={COLUMNS}
            defaultSort={BY_NAME}
            search="Search name or description"
            actions={ACTIONS}
            refreshMs={30_000}
            aside={<ToAutostart kind="systemd" />}
            empty="No services"
        />
    );
}
