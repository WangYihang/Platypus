import { useMemo } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import { type T, useT, word } from "@/i18n";

interface FirewallRule {
    id?: string;
    name?: string;
    direction?: string;
    action?: string;
    protocol?: string;
    src?: string;
    dst?: string;
    srcPort?: string;
    dstPort?: string;
    enabled?: boolean;
    profile?: string;
    chain?: string;
}

interface ListFirewallRulesResponse extends PluginAnswer {
    rules?: FirewallRule[];
}

const ACTION_TONE: Record<string, Tone> = {
    allow: "success",
    pass: "success",
    deny: "danger",
    drop: "danger",
    reject: "danger",
    block: "danger",
    log: "warning",
    masquerade: "warning",
};

const actionLabel = (action: string) => word("system:firewall.actions", action);

// Rules apply in the order they come in, so that is the order shown.
const columns = (t: T): readonly CompleteColumn<FirewallRule>[] => [
    field("name", t("system:firewall.rule"), { primary: true, text: (r) => r.name || r.chain || r.id }),
    field("direction", t("system:firewall.direction"), { filter: true, label: (d) => word("system:firewall.directions", d) }),
    field("action", t("system:columns.action"), {
        label: actionLabel,
        filter: true,
        phone: "beside",
        cell: (r) => <Badge tone={ACTION_TONE[r.action?.toLowerCase() ?? ""] ?? "neutral"}>{actionLabel(r.action || "—")}</Badge>,
    }),
    field("protocol", t("system:columns.protocol"), { filter: true }),
    field("src", t("system:columns.source"), { mono: true, cut: true, phone: "left", text: (r) => addrPort(t, r.src, r.srcPort) }),
    field("dst", t("system:firewall.destination"), {
        mono: true,
        cut: true,
        phone: "right",
        text: (r) => addrPort(t, r.dst, r.dstPort),
    }),
    field("enabled", t("system:columns.enabled"), {
        text: (r) => (r.enabled === false ? "off" : "on"),
        label: (v) => word("system:shared.onOff", v),
        filter: true,
    }),
    field("profile", t("system:firewall.profile"), { hidden: true }),
];

function addrPort(t: T, addr = "", port = "") {
    const a = addr && addr !== "any" ? addr : t("system:firewall.any");
    return port && port !== "any" ? `${a}:${port}` : a;
}

export function Firewall(plugin: PluginUIProps) {
    const t = useT();
    return (
        <PluginTable<ListFirewallRulesResponse, FirewallRule>
            plugin={plugin}
            method="list_firewall_rules"
            id="firewall-rules"
            noun="rule"
            toggles={[{ id: "include_disabled", label: t("system:shared.includeDisabled") }]}
            request={(on) => ({ include_disabled: on.includes("include_disabled") })}
            paged
            hostSearch="filter"
            rowsFrom={(r) => r.rules}
            rowID={ruleID}
            columns={useMemo(() => columns(t), [t])}
            search={t("system:firewall.search")}
            empty={t("system:firewall.none")}
        />
    );
}

const ruleID = (r: FirewallRule) => JSON.stringify(r);
