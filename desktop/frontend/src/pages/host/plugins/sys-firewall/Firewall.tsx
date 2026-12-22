import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";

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

const on = (r: FirewallRule) => (r.enabled === false ? "Off" : "On");

// Rules apply in the order they come in, so that is the order shown.
const COLUMNS: readonly CompleteColumn<FirewallRule>[] = [
    field("name", "Rule", { primary: true, text: (r) => r.name || r.chain || r.id }),
    field("direction", "Direction", { filter: true }),
    field("action", "Action", {
        filter: true,
        phone: "beside",
        cell: (r) => <Badge tone={ACTION_TONE[r.action?.toLowerCase() ?? ""] ?? "neutral"}>{r.action || "—"}</Badge>,
    }),
    field("protocol", "Protocol", { filter: true }),
    field("src", "Source", { mono: true, cut: true, phone: "left", text: (r) => addrPort(r.src, r.srcPort) }),
    field("dst", "Destination", { mono: true, cut: true, phone: "right", text: (r) => addrPort(r.dst, r.dstPort) }),
    field("enabled", "Enabled", { text: on, filter: true }),
    field("profile", "Profile", { hidden: true }),
];

function addrPort(addr = "", port = "") {
    const a = addr || "any";
    return port && port !== "any" ? `${a}:${port}` : a;
}

const TOGGLES = [{ id: "include_disabled", label: "Include disabled" }];

export function Firewall(plugin: PluginUIProps) {
    return (
        <PluginTable<ListFirewallRulesResponse, FirewallRule>
            plugin={plugin}
            method="list_firewall_rules"
            id="firewall-rules"
            noun="rule"
            toggles={TOGGLES}
            request={(on) => ({ include_disabled: on.includes("include_disabled") })}
            paged
            hostSearch="filter"
            rowsFrom={(r) => r.rules}
            rowID={ruleID}
            columns={COLUMNS}
            search="Search name, address or port"
            empty="No firewall rules"
        />
    );
}

const ruleID = (r: FirewallRule) => JSON.stringify(r);
