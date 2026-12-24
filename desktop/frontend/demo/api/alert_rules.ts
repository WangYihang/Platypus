import type * as api from "@/lib/api/schema.gen";
import { ALERT_KINDS } from "@/pages/alerts/kinds";
import type { AlertKind } from "@/lib/api";

import type { Host } from "../world/host";
import { ADA } from "../world/people";
import { DAY, HOUR, OPENED, now } from "../world/time";
import { PROJECT, fleet } from "../world/world";
import { USER } from "./about";
import { type Hit, SCALE, hitsOf } from "./alert_hits";
import { STARTED } from "./project";
import { P, type Routes, Refusal, notFound } from "./server";

const NAMES: Record<AlertKind, string> = {
    ssh_key_added: "New SSH key", login_after_failures: "Login after failed attempts", finding_new: "New security finding", login_failures: "Many failed logins", host_offline: "Host offline", usage_high: "High usage",
    host_health: "Host health", service_failed: "Failed service", backup_problem: "Backup problem", oom_kill: "Out of memory", item_new: "New on a host", file_changed: "Watched file changed",
};
/** What Platypus leaves off until somebody wants it; ada turned most of them on. */
const STILL_OFF = new Set<AlertKind>(["item_new"]);
const TURNED_ON = new Set<AlertKind>(["login_failures", "host_offline", "usage_high"]);

const PHONE = { id: "channel-phone", name: "Phone of ada" };

const rules: api.AlertRuleView[] = (Object.keys(ALERT_KINDS) as AlertKind[]).map((kind, i) => {
    const edited = TURNED_ON.has(kind);
    const at = (STARTED + (edited ? 3 * DAY + i * 41 : 0)) * 1000;
    return {
        id: `rule-${kind}`, project_id: PROJECT, kind, name: NAMES[kind], builtin: true, default_name: true, enabled: !STILL_OFF.has(kind), severity: ALERT_KINDS[kind].severity, params: ALERT_KINDS[kind].params, scope: {}, cooldown_sec: HOUR,
        channels: ["critical", "high"].includes(ALERT_KINDS[kind].severity) ? [PHONE] : [], active_from_ms: at, updated_at_ms: at, ...(edited && { updated_by: ADA.id, updated_by_name: ADA.name }),
    };
});
rules.push({
    ...rules.find((r) => r.kind === "usage_high")!, id: "rule-shop-cpu", name: "Shop servers busy", builtin: false, default_name: false, params: { metric: "cpu", limit_percent: 85, high_min: 10 }, scope: { tag: "role=web" }, channels: [PHONE],
    active_from_ms: (OPENED - 61 * DAY - 7213) * 1000, updated_at_ms: (OPENED - 61 * DAY - 7213) * 1000,
});

const hasTag = (h: Host, tag: string) => h.tags.some((t) => t.key === tag || `${t.key}=${t.value}` === tag);
const inScope = (h: Host, { tag, not_tag }: api.AlertScope) => (!tag || hasTag(h, tag)) && !(not_tag && hasTag(h, not_tag));

export interface Raised extends Hit {
    host: Host;
    rule: api.AlertRuleView;
}

/** What the rules find now. One that is off, or a host out of its scope, has nothing to say. */
export const raised = (): Raised[] =>
    rules.filter((r) => r.enabled).flatMap((rule) => fleet.filter((h) => inScope(h, rule.scope)).flatMap((host) => hitsOf(host, rule.kind, rule.params).map((hit) => ({ ...hit, host, rule, severity: hit.severity ?? rule.severity }))));

function preview({ kind, params = {}, scope = {} }: api.AlertRulePreviewRequest): api.Preview {
    const hosts = fleet.filter((h) => inScope(h, scope));
    const found = hosts.flatMap((h) => hitsOf(h, kind, params).map((hit) => ({ h, hit })));
    return {
        hosts_in_scope: hosts.length, hosts_checked: hosts.length, hosts: new Set(found.map((f) => f.h)).size, found: found.length, from_ms: (now() - 2 * DAY) * 1000,
        examples: found.slice(0, 10).map(({ h, hit }) => ({ host_id: h.id, hostname: h.facts.name, title: hit.title, detail: hit.detail, texts: hit.texts })),
    };
}

const channelsOf = (ids: string[] | undefined) => ids && { channels: ids.map((id) => (id === PHONE.id ? PHONE : { id, name: id })) };
const edited = () => ({ updated_at_ms: now() * 1000, updated_by: USER.id, updated_by_name: USER.username });

function ruleOf(id = ""): api.AlertRuleView {
    const rule = rules.find((r) => r.id === id);
    if (!rule) throw notFound("rule");
    return rule;
}

export const alertRuleRoutes: Routes = {
    [`GET ${P}/alert_rules`]: (): api.AlertRulesPage => ({ rules: rules, collection_interval_sec: SCALE.collected }),
    [`POST ${P}/alert_rules/preview`]: async (c) => preview(await c.json<api.AlertRulePreviewRequest>()),
    [`POST ${P}/alert_rules`]: async (c) => {
        const { channel_ids, kind, ...fields } = await c.json<api.AlertRuleCreateRequest>();
        const rule: api.AlertRuleView = {
            id: `rule-${now()}`, project_id: PROJECT, kind, name: NAMES[kind], builtin: false, enabled: true, severity: ALERT_KINDS[kind].severity, params: ALERT_KINDS[kind].params, scope: {}, cooldown_sec: HOUR, channels: [], active_from_ms: now() * 1000,
            ...fields, ...channelsOf(channel_ids), ...edited(),
        };
        rules.push(rule);
        return rule;
    },
    [`PATCH ${P}/alert_rules/:rule`]: async (c) => {
        const { channel_ids, ...fields } = await c.json<api.AlertRuleFields>();
        const rule = ruleOf(c.at.rule);
        if (fields.name && fields.name !== rule.name) rule.default_name = false;
        return Object.assign(rule, fields, channelsOf(channel_ids), edited());
    },
    [`DELETE ${P}/alert_rules/:rule`]: ({ at }) => {
        const rule = ruleOf(at.rule);
        if (rule.builtin) throw new Refusal(409, "conflict", "a built-in rule cannot be deleted, only turned off");
        rules.splice(rules.indexOf(rule), 1);
        return { deleted: true };
    },
};
