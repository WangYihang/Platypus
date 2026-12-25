import type * as api from "@/lib/api/schema.gen";
import { ALERT_KINDS } from "@/pages/alerts/kinds";
import type { AlertKind } from "@/lib/api";

import type { Host } from "../world/host";
import { DAY, HOUR, OPENED, now } from "../world/time";
import type { ProjectData } from "../world/contract";
import { hostsIn, perProject, projectOf } from "../world/world";
import { USER } from "./about";
import { type Hit, SCALE, hitsOf } from "./alert_hits";
import { inScope } from "./host_tags";
import { STARTED } from "./project";
import { type Call, P, type Routes, Refusal, notFound } from "./server";

const NAMES: Record<AlertKind, string> = {
    ssh_key_added: "New SSH key", login_after_failures: "Login after failed attempts", finding_new: "New security finding", login_failures: "Many failed logins", host_offline: "Host offline", usage_high: "High usage", disk_filling: "Disk filling up",
    host_health: "Host health", service_failed: "Failed service", backup_problem: "Backup problem", oom_kill: "Out of memory", item_new: "New on a host", file_changed: "Watched file changed",
    host_indirect: "Host connected through another", vulnerability_new: "New vulnerability", machine_changed: "Different machine", script_failed: "Scheduled script failed",
};
/** What Platypus leaves off until somebody wants it. */
const STILL_OFF = new Set<AlertKind>(["item_new", "host_indirect", "machine_changed"]);
const TURNED_ON = new Set<AlertKind>(["login_failures", "host_offline", "usage_high"]);

const channelOf = ({ channel }: ProjectData) => ({ id: "channel-phone", name: channel });

function rulesOf(project: ProjectData): api.AlertRuleView[] {
    const channels = [channelOf(project)];
    const rules = (Object.keys(ALERT_KINDS) as AlertKind[]).map((kind, i): api.AlertRuleView => {
        const edited = TURNED_ON.has(kind);
        const at = (STARTED + (edited ? 3 * DAY + i * 41 : 0)) * 1000;
        const { severity, params } = ALERT_KINDS[kind];
        return {
            id: `rule-${kind}`, project_id: project.id, kind, name: NAMES[kind], builtin: true, default_name: true, enabled: !STILL_OFF.has(kind), severity, params, scope: {}, cooldown_sec: HOUR,
            channels: ["critical", "high"].includes(severity) ? channels : [], active_from_ms: at, updated_at_ms: at, ...(edited && { updated_by: USER.id, updated_by_name: USER.username }),
        };
    });
    const at = (OPENED - 61 * DAY - 7213) * 1000;
    const { name, tag } = project.busyRule;
    return [...rules, { ...rules.find((r) => r.kind === "usage_high")!, id: "rule-busy", name, builtin: false, default_name: false, params: { metric: "cpu", limit_percent: 85, high_min: 10 }, scope: { tag }, channels, active_from_ms: at, updated_at_ms: at }];
}
export const rulesIn = perProject(rulesOf);

export interface Raised extends Hit {
    host: Host;
    rule: api.AlertRuleView;
}

/** What the rules find now. One that is off, or a host out of its scope, has nothing to say. */
export const raised = (project?: string): Raised[] =>
    rulesIn(project).filter((r) => r.enabled).flatMap((rule) => hostsIn(project).filter((h) => inScope(h, rule.scope)).flatMap((host) => hitsOf(host, rule.kind, rule.params).map((hit) => ({ ...hit, host, rule, severity: hit.severity ?? rule.severity }))));

function preview(project: string | undefined, { kind, params = {}, scope = {} }: api.AlertRulePreviewRequest): api.Preview {
    const hosts = hostsIn(project).filter((h) => inScope(h, scope));
    const found = hosts.flatMap((h) => hitsOf(h, kind, params).map((hit) => ({ h, hit })));
    return {
        hosts_in_scope: hosts.length, hosts_checked: hosts.length, hosts: new Set(found.map((f) => f.h)).size, found: found.length, from_ms: (now() - 2 * DAY) * 1000,
        examples: found.slice(0, 10).map(({ h, hit }) => ({ host_id: h.id, hostname: h.facts.name, title: hit.title, detail: hit.detail, texts: hit.texts })),
    };
}

const channelsOf = (project: string | undefined, ids: string[] | undefined) => ids && { channels: ids.length > 0 ? [channelOf(projectOf(project))] : [] };
const edited = () => ({ updated_at_ms: now() * 1000, updated_by: USER.id, updated_by_name: USER.username });

function ruleOf({ at }: Call): api.AlertRuleView {
    const rule = rulesIn(at.project).find((r) => r.id === at.rule);
    if (!rule) throw notFound("rule");
    return rule;
}

export const alertRuleRoutes: Routes = {
    [`GET ${P}/alert_rules`]: ({ at }): api.AlertRulesPage => ({ rules: rulesIn(at.project), collection_interval_sec: SCALE.collected }),
    [`POST ${P}/alert_rules/preview`]: async (c) => preview(c.at.project, await c.json<api.AlertRulePreviewRequest>()),
    [`POST ${P}/alert_rules`]: async (c) => {
        const { channel_ids, kind, ...fields } = await c.json<api.AlertRuleCreateRequest>();
        const rule: api.AlertRuleView = {
            id: `rule-${now()}`, project_id: c.at.project!, kind, name: NAMES[kind], builtin: false, enabled: true, severity: ALERT_KINDS[kind].severity, params: ALERT_KINDS[kind].params, scope: {}, cooldown_sec: HOUR, channels: [], active_from_ms: now() * 1000,
            ...fields, ...channelsOf(c.at.project, channel_ids), ...edited(),
        };
        rulesIn(c.at.project).push(rule);
        return rule;
    },
    [`PATCH ${P}/alert_rules/:rule`]: async (c) => {
        const { channel_ids, ...fields } = await c.json<api.AlertRuleFields>();
        const rule = ruleOf(c);
        if (fields.name && fields.name !== rule.name) rule.default_name = false;
        return Object.assign(rule, fields, channelsOf(c.at.project, channel_ids), edited());
    },
    [`DELETE ${P}/alert_rules/:rule`]: (c) => {
        const rule = ruleOf(c);
        const rules = rulesIn(c.at.project);
        if (rule.builtin) throw new Refusal(409, "conflict", "a built-in rule cannot be deleted, only turned off");
        rules.splice(rules.indexOf(rule), 1);
        return { deleted: true };
    },
};
