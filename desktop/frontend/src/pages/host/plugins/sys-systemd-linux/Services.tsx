import { useMemo } from "react";
import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import type { Acting } from "@/lib/api";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import { ToAutostart } from "../sys-autostart/ToAutostart";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import type { RowAction } from "../shared/RowActions";
import { type T, useT, word } from "@/i18n";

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

const stateLabel = (state: string) => word("system:services.states", state);

const columns = (t: T): readonly CompleteColumn<Unit>[] => [
    field("name", t("system:columns.service"), { primary: true, mono: true }),
    field("active", t("system:columns.state"), {
        label: stateLabel,
        filter: true,
        phone: "left",
        cell: (u) => <Badge tone={STATE_TONE[u.active] ?? "neutral"}>{stateLabel(u.active)}</Badge>,
    }),
    field("load", t("system:services.load"), { filter: true, hidden: true }),
    field("sub", t("system:services.sub"), { phone: "right" }),
    field("description", t("system:columns.description"), { cut: true }),
];

const act = (action: Acting["action"]) => ({ id: action, method: "unit_action", args: (u: Unit) => ({ name: u.name, action }) });

const actions = (t: T): readonly RowAction<Unit>[] => [
    {
        label: t("system:services.restart"),
        ...act("restart"),
        confirm: (u) => t("system:services.confirmRestartUnit", { name: u.name }),
    },
    { label: t("system:services.start"), ...act("start") },
    {
        label: t("system:services.stop"),
        ...act("stop"),
        confirm: (u) => t("system:services.confirmStop", { name: u.name }),
        danger: true,
    },
    { label: t("system:services.enable"), ...act("enable") },
    { label: t("system:services.disable"), ...act("disable"), danger: true },
];

const BY_NAME = { id: "name", desc: false };
const name = (u: Unit) => u.name;
const SERVICES = () => ({ unit_type: "service" });

export function SystemdServices(plugin: PluginUIProps) {
    const t = useT();
    const texts = useMemo(() => ({ columns: columns(t), actions: actions(t) }), [t]);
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
            {...texts}
            stateColumn="active"
            defaultSort={BY_NAME}
            search={t("system:services.search")}
            refreshMs={30_000}
            aside={<ToAutostart kind="systemd" />}
            empty={t("system:services.none")}
        />
    );
}
