// Updates of the packages on many hosts: first what would change, then the installation.

import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import type { Host } from "../world/host";
import { type Package, install, isKernel, managerOf, pending, waitsForRestart } from "../world/packages";
import { changed } from "../world/changes";
import { DAY } from "../world/time";
import { fleet } from "../world/world";
import { collectNow } from "./audits";
import { type Task, type Work, addTask, taskOf, viewOf } from "./bulk_tasks";
import { P, Refusal, type Routes } from "./server";
import { builtFrom, foundOn, vulnerabilityOn, waitFor } from "./vulnerabilities";

type Request = { security_only?: boolean } & Partial<Pick<api.PackageCheck, "vulnerability" | "packages" | "security_only">>;
type Row = Parameters<Work>[2];
/** Outside of the shell nothing can stop it, and it takes as long. */
const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

const titleOf = ({ vulnerability, security_only }: Request) => vulnerability ?? (security_only ? "security updates" : "all updates");
const line = (h: Host, p: Package) => (h.rpm ? `  Upgrading        : ${p.name}-${p.next}.${p.arch}\n` : `Setting up ${p.name} (${p.next}) ...\n`);

/** What would be installed, and what stays: a kernel would need the restart that the demo has not. */
async function planOf(h: Host, { security_only: security, packages: only }: Request) {
    const built = only && (await builtFrom(h, only));
    const wanted = pending(h).filter((p) => (security && p.security) || built?.has(p.name) || (!security && !only));
    const [held, packages] = [wanted.filter((p) => isKernel(p)), wanted.filter((p) => !isKernel(p))];
    const report: api.PackageUpdates = {
        manager: h.rpm ? "dnf" : "apt", updated: packages.length, added: 0, removed: 0, held: held.map((p) => p.name), changes: packages.map((p) => ({ name: p.name, from: p.version, to: p.next })), log: "",
    };
    return { packages, report };
}

function step(row: Row, phase: api.PackageUpdates["phase"]) {
    row.packages = { updated: 0, added: 0, removed: 0, ...row.packages, phase };
    changed();
}

const check: Work = async (h, request, row) => {
    if (!h.linux) return { state: "failed", code: "unsupported", error: "only Linux hosts with apt or dnf" };
    for (const phase of ["starting", "refreshing", "checking"] as const) {
        step(row, phase);
        await wait(250);
    }
    if (request.security_only && h.facts.system.distribution?.silent) return { state: "failed", code: "no_security_list", error: "the repositories of the host do not say which updates are for security" };
    const { report } = await planOf(h, request);
    const text = `${managerOf(h)}: ${report.updated} to upgrade, 0 to install, 0 to remove, ${report.held!.length} held back.\n`;
    const packages = { ...report, log: text };
    const { vulnerability, packages: of = [] }: Request = request;
    if (!vulnerability) return { state: "succeeded", packages };
    const had = await vulnerabilityOn(h, vulnerability, of);
    const built = await builtFrom(h, of);
    const fix = { vulnerability, package: of[0]!, from: had?.installed, to: report.changes!.find((c) => built.has(c.name))?.to, fixed: had?.fixed };
    if (!had) return { state: "succeeded", code: "repaired", packages: { ...packages, fix } };
    if (report.changes!.some((c) => built.has(c.name))) return { state: "succeeded", code: "updatable", packages: { ...packages, fix } };
    const held = report.held!.filter((name) => built.has(name));
    if (held.length > 0) return { state: "failed", code: "held", error: `held back on the host: ${held.join(", ")}`, packages: { ...packages, fix: { ...fix, in_the_way: held } } };
    const code = had.pro && !had.fixed ? "needs_pro" : "no_repair";
    return { state: "failed", code, error: "the repositories of the host do not have the repair", packages: { ...packages, fix: { ...fix, to: had.installed } } };
};

const installOn: Work = async (h, request, row) => {
    step(row, "installing");
    const { packages, report } = await planOf(h, request);
    const before = await foundOn(h);
    for (const p of packages) {
        await wait(40);
        report.log += line(h, p);
        install(p);
        changed();
    }
    step(row, "collecting");
    collectNow(h);
    const { vulnerability, packages: of = [] }: Request = request;
    const done: api.PackageUpdates = { ...report, restart: waitsForRestart(h) ? "needed" : "not_needed" };
    if (!vulnerability) return { state: "succeeded", packages: done };
    const services = SERVICES.filter((name) => h.services.some((s) => s.name.replace(/\.service$/, "") === name));
    const had = before.filter((f) => of.includes(f.package) && !f.waits);
    if (services.length > 0) waitFor(h, had, services);
    const built = await builtFrom(h, of);
    const fix = { vulnerability, package: of[0]!, from: had[0]?.installed, to: packages.find((p) => built.has(p.name))?.next, services };
    return { state: "succeeded", code: services.length > 0 ? "needs_service_restart" : "repaired", packages: { ...done, fix } };
};

/** Those that use a library until they are restarted. */
const SERVICES = ["nginx", "postgresql", "ssh", "sshd"];

/** On how many hosts there is something to install. */
const found = (task: Task) => task.hosts.filter((row) => row.state === "succeeded" && row.packages?.changes?.length);

export const packageUpdateRoutes: Routes = {
    [`POST ${P}/package_updates/check`]: async (c) => {
        const { agent_ids: agents, security_only, vulnerability, packages, selector } = await c.json<api.PackageCheck>();
        const hosts = fleet.filter((h) => agents.includes(h.agentID));
        const request = { security_only, vulnerability, packages };
        return viewOf(addTask(world.visitor, hosts, { kind: "package_check", title: titleOf(request), request, selector, work: check }));
    },
    [`POST ${P}/package_updates/install`]: async (c) => {
        const { check_id, agent_ids: agents, restart = false } = await c.json<api.PackageInstall>();
        const task = taskOf(check_id);
        const { state, finished_at_ms = 0 } = viewOf(task);
        if (state !== "finished") throw new Refusal(409, "conflict", "the check is still running");
        if (Date.now() - finished_at_ms > DAY * 1000) throw new Refusal(409, "conflict", "the check is older than a day; check again");
        if (restart) throw new Refusal(400, "unsupported", "This is not part of the demo: a restart after the updates.");
        const hosts = found(task).filter((row) => !agents || agents.includes(row.agent_id)).flatMap((row) => fleet.find((h) => h.id === row.host_id) ?? []);
        if (hosts.length === 0) throw new Refusal(409, "conflict", "the check found no updates to install");
        const request = { ...task.request, check_id, restart };
        return viewOf(addTask(world.visitor, hosts, { kind: "package_install", title: titleOf(request as Request), request, selector: task.selector, work: installOn }));
    },
};
