import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import type { RowAction } from "../shared/RowActions";

interface Unit {
    name?: string; // Windows
    label?: string; // Darwin
    displayName?: string;
    status?: string;
    startType?: string;
    active?: string;
}

interface ListUnitsResponse extends PluginAnswer {
    units?: Unit[];
}

const STATE_TONE: Record<string, Tone> = {
    running: "success",
    active: "success",
    failed: "danger",
    paused: "warning",
};

const name = (u: Unit) => u.name ?? u.label ?? "";
const status = (u: Unit) => u.status ?? u.active ?? "unknown";

const COLUMNS: readonly CompleteColumn<Unit>[] = [
    field("name", "Service", { primary: true, mono: true, text: name }),
    field("displayName", "Display name", { cut: true, phone: "below" }),
    field("status", "Status", {
        text: status,
        filter: true,
        phone: "left",
        cell: (u) => <Badge tone={STATE_TONE[status(u)] ?? "neutral"}>{status(u)}</Badge>,
    }),
    field("startType", "Start type", { filter: true, phone: "right" }),
];

const act = (action: string) => ({ method: "unit_action", args: (u: Unit) => ({ name: name(u), action }) });

const ACTIONS: readonly RowAction<Unit>[] = [
    { id: "start", label: "Start", ...act("start") },
    { id: "stop", label: "Stop", ...act("stop"), confirm: (u) => `Stop ${name(u)}?`, danger: true },
    { id: "restart", label: "Restart", ...act("restart"), confirm: (u) => `Restart ${name(u)}?` },
];

const BY_NAME = { id: "name", desc: false };

// Services are launchd jobs on macOS and services on Windows.
export function Services(plugin: PluginUIProps) {
    return (
        <PluginTable<ListUnitsResponse, Unit>
            plugin={plugin}
            method="list_units"
            id="services"
            noun="service"
            paged
            hostSearch="filter"
            rowsFrom={(r) => r.units}
            rowID={name}
            columns={COLUMNS}
            defaultSort={BY_NAME}
            search="Search name"
            actions={ACTIONS}
            refreshMs={30_000}
            empty="No services"
        />
    );
}
