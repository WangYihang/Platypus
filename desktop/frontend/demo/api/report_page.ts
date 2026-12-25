// A report as a page of its own, as internal/hostreport makes it, with the style of that one.

import type * as api from "@/lib/api/schema.gen";

import style from "../../../../internal/hostreport/report.css?raw";
import { DAY, HOUR, MINUTE, iso } from "../world/time";

/** Text that is HTML already; all other is escaped. */
class Html {
    constructor(readonly text: string) {}
}
type Part = string | number | undefined | Html | Html[];

const ENTITIES: Record<string, string> = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&#34;", "'": "&#39;" };
const show = (part: Part): string => (part instanceof Html ? part.text : Array.isArray(part) ? part.map((p) => p.text).join("") : String(part ?? "").replace(/[&<>"']/g, (c) => ENTITIES[c]!));
const html = (texts: TemplateStringsArray, ...parts: Part[]) => new Html(String.raw({ raw: texts }, ...parts.map(show)));

const NOTHING = html``;
const time = (unix?: number) => (unix ? iso(unix).slice(0, 16).replace("T", " ") : "");
const count = (n: number) => n.toLocaleString("en-US");
const code = (text?: string) => (text ? html`<code>${text}</code>` : NOTHING);
const soft = (text: string) => html`<p class="soft">${text}</p>`;
const severity = (s: string) => html`<span class="sev ${s}">${s}</span>`;
const line = (part: Part) => html`<span class="t">${part}</span>`;
const words = (id: string) => id.replaceAll("_", " ");

function age(seconds: number): string {
    if (seconds < 2 * MINUTE) return "less than 2 minutes";
    if (seconds < 2 * HOUR) return `${Math.floor(seconds / MINUTE)} minutes`;
    return seconds < 2 * DAY ? `${Math.floor(seconds / HOUR)} hours` : `${count(Math.floor(seconds / DAY))} days`;
}

function table(head: string[], rows: Part[][]): Html {
    if (rows.length === 0) return soft("None.");
    return html`<div class="scroll"><table><thead><tr>${head.map((h) => html`<th>${h}</th>`)}</tr></thead><tbody>${rows.map((r) => html`<tr>${r.map((c) => html`<td>${c}</td>`)}</tr>`)}</tbody></table></div>`;
}
const names = ({ items }: api.ReportItems) => html`<ul class="cols">${items.map((i) => html`<li>${i.name} <span class="soft">${i.value}</span></li>`)}</ul>`;

const logins = (all: api.AuthLogin[]) => table(["User", "When", "From", "Terminal"], all.map((l) => [l.user, time(l.ts_us / 1e6), l.remote_ip, l.tty]));
const tally = (all: api.AuthTally[]) => table(["Value", "Failed logins", "Last"], all.map((t) => [t.value, count(t.failures), time(t.last_us / 1e6)]));

/** How many rows a section has, and the section. */
const BODIES: { [K in api.ReportSection["section"]]: (of: NonNullable<api.HostReport[K]>, r: api.HostReport) => [rows: number, body: Html] } = {
    findings: ({ items, counts }) => [items.length, html`<p>${Object.entries(counts).map(([s, n]) => `${n} ${s}`).join(", ")}.</p>${items.map((f) => html`<div class="finding"><h3>${severity(f.severity)} ${f.title} <code class="soft">${f.check_id}</code></h3><p>${f.description}</p><pre>${f.evidence}</pre><p><strong>Fix:</strong> ${f.remediation}</p></div>`)}`],
    alerts: ({ items }) => [items.length, table(["Severity", "Alert", "State", "Times", "Opened", "Last seen"], items.map((a) => [severity(a.severity), html`${a.title}<br><span class="soft">${a.detail}</span>`, a.state, a.count, time(a.opened_at_ms / 1000), time(a.last_seen_at_ms / 1000)]))],
    config: ({ items }) => [items.length, html`${soft("Where they are. The secrets themselves are not in this report.")}${table(["Risk", "What", "Where", "Fix"], items.map((l) => [severity(l.risk), l.title, code(l.location), l.remediation]))}`],
    ssh: ({ version, accounts, keys, settings }) => [
        keys.items.length,
        html`<p>${version}</p><h3>Accounts that can log in or have keys</h3>${table(["User", "UID", "Shell", "Authorized keys"], accounts.items.map((a) => [a.user, a.uid, code(a.shell), a.authorized_keys]))}
<h3>Keys</h3>${table(["For", "Key", "Comment", "Last login here"], keys.items.map((k) => [k.kind === "host" ? "the host itself" : k.user, html`${k.key_type} ${k.bits}<br>${code(k.fingerprint)}<br><code class="soft">${k.path}${k.line ? `:${k.line}` : ""}</code>`, k.comment, time((k.last_login?.host_us ?? 0) / 1e6)]))}
<h3>sshd settings in effect</h3>${table(["Setting", "Value"], settings.items.map((s) => [code(s.keyword), code(s.value)]))}`,
    ],
    logins: (l) => [
        l.last_logins.length,
        html`<p>Since ${time(l.since_unix)}.</p>${table(["Event", "Times"], Object.entries(l.counts).map(([kind, n]) => [words(kind), count(n)]))}<h3>Last login of each user</h3>${logins(l.last_logins)}<h3>Addresses with the most failed logins</h3>${tally(l.top_failed_remotes)}<h3>Names with the most failed logins</h3>${tally(l.top_failed_users)}`,
    ],
    autostart: ({ items }, { commands }) => [
        items.length,
        table(["Kind", "Name", "User", "When", ...(commands ? ["Command"] : []), "Flags"], items.map((e) => [line(e.kind), html`${e.name}<br><code class="soft">${e.path}${e.line ? `:${e.line}` : ""}</code>`, line(e.user), line(html`${words(e.trigger)}<br>${code(e.schedule)}`), ...(commands ? [e.commands?.map((c) => html`${code(c.command)}<br>`)] : []), e.flags?.map(words).join(", ")])),
    ],
    containers: ({ items, images }, { commands }) => [items.length, html`<p>${images} ${images === 1 ? "image" : "images"} on the host.</p>${table(["Name", "Image", "State", "Ports", ...(commands ? ["Command"] : [])], items.map((c) => [c.name, c.image, c.state, code(c.ports?.join(" ")), ...(commands ? [code(c.command)] : [])]))}`],
    environment: ({ items }, { values }) => [items.length, table(["Name", ...(values ? ["Value"] : []), "Processes", "Files"], items.map((v) => [code(v.name), ...(values ? [code(v.value)] : []), v.processes, v.files]))],
    history: ({ users, recent }) => [
        users.items.length,
        html`${table(["User", "Shell", "Commands", "Last with a time"], users.items.map((u) => [u.username, u.shell, count(u.commands), time(u.last_unix)]))}${recent ? html`<h3>Last commands</h3><p><strong>${recent.items.length} of ${count(recent.total)} shown</strong>, ${recent.order}.</p>${table(["When", "User", "Command"], recent.items.map((c) => [time(c.at_unix), c.username, code(c.command)]))}` : NOTHING}`,
    ],
    processes: ({ items }, { commands }) => [items.length, table(["Name", "User", ...(commands ? ["Command"] : []), "Running"], items.map((p) => [p.name, p.user, ...(commands ? [code(p.command)] : []), p.count]))],
    listeners: (l) => [l.items.length, names(l)],
    services: (l) => [l.items.length, names(l)],
    packages: (l) => [l.items.length, html`${soft(`From ${l.source}.`)}${names(l)}`],
};

const bodyOf = <K extends api.ReportSection["section"]>(name: K, r: api.HostReport): [number, Html] | undefined => {
    const of = r[name];
    return of ? BODIES[name](of, r) : undefined;
};

export function pageOf(r: api.HostReport): string {
    const { host } = r;
    const at = r.generated_at_unix;
    const sections = r.sections.map((s) => ({ ...s, body: bodyOf(s.section, r) }));
    const facts = [...host.facts, { name: "Started", value: time(host.boot_time_unix) }, { name: "First seen", value: time(host.first_seen_at_unix) }];
    const contents = table(["Section", "Data from", "Shown", "State"], sections.map((s) => [s.title, time(s.collected_at_unix), s.body && count(s.body[0]), s.body ? "Included" : "Left out by the author."]));
    return html`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${host.hostname} - host report ${time(at)}</title><style>${new Html(style)}</style></head><body><header>
<p class="soft">Host report</p><h1>${host.hostname}</h1><p>${host.online ? "Online" : `Offline, last seen ${time(host.last_seen_at_unix)}`}. Project ${host.project}.</p>
<p class="soft">Made ${time(at)} by ${r.generated_by} from what the server had stored. ${r.commands ? "Commands are in this report." : "Commands were left out."} ${r.values ? "Values of environment variables are in this report." : "Values of environment variables were left out."} All times are UTC.</p>
<p>${host.tags.map((t) => html`<span class="tag">${t.key}=${t.value}</span> `)}</p>${host.note ? html`<p class="note">${host.note}</p>` : NOTHING}
<dl class="facts">${facts.map((f) => html`<div><dt>${f.name}</dt><dd>${f.value}</dd></div>`)}</dl></header><h2>Contents</h2>${contents}
${sections.filter((s) => s.body).map((s) => html`<section><h2>${s.title}</h2>${soft(s.section === "alerts" ? "Open and acknowledged alerts when this report was made." : `Data from ${time(s.collected_at_unix)}, ${age(at - (s.collected_at_unix ?? at))} before this report.`)}${s.body![1]}</section>`)}</body></html>`.text;
}
