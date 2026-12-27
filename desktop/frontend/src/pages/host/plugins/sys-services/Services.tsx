import { useMemo } from "react";
import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import type { Acting } from "@/lib/api";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import type { RowAction } from "../shared/RowActions";
import { type T, useT, word } from "@/i18n";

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

const stateLabel = (state: string) => word("system:services.states", state);

const columns = (t: T): readonly CompleteColumn<Unit>[] => [
    field("name", t("system:columns.service"), { primary: true, mono: true, text: name }),
    field("displayName", t("system:services.displayName"), { cut: true, phone: "below" }),
    field("status", t("system:columns.status"), {
        text: status,
        label: stateLabel,
        filter: true,
        phone: "left",
        cell: (u) => <Badge tone={STATE_TONE[status(u)] ?? "neutral"}>{stateLabel(status(u))}</Badge>,
    }),
    field("startType", t("system:services.startType"), {
        label: (type) => word("system:services.startTypes", type),
        filter: true,
        phone: "right",
    }),
];

const act = (action: Acting["action"]) => ({ id: action, method: "unit_action", args: (u: Unit) => ({ name: name(u), action }) });

const actions = (t: T): readonly RowAction<Unit>[] => [
    { label: t("system:services.start"), ...act("start") },
    {
        label: t("system:services.stop"),
        ...act("stop"),
        confirm: (u) => t("system:services.confirmStop", { name: name(u) }),
        danger: true,
    },
    {
        label: t("system:services.restart"),
        ...act("restart"),
        confirm: (u) => t("system:services.confirmRestart", { name: name(u) }),
    },
];

const BY_NAME = { id: "name", desc: false };

// Services are launchd jobs on macOS and services on Windows.
export function Services(plugin: PluginUIProps) {
    const t = useT();
    const texts = useMemo(() => ({ columns: columns(t), actions: actions(t) }), [t]);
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
            {...texts}
            stateColumn="status"
            defaultSort={BY_NAME}
            search={t("system:services.searchName")}
            refreshMs={30_000}
            empty={t("system:services.none")}
        />
    );
}
