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

type Row = Parameters<Work>[2];
/** Outside of the shell nothing can stop it, and it takes as long. */
const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

const titleOf = (security = false) => (security ? "security updates" : "all updates");
const line = (h: Host, p: Package) => (h.rpm ? `  Upgrading        : ${p.name}-${p.next}.${p.arch}\n` : `Setting up ${p.name} (${p.next}) ...\n`);

/** What would be installed, and what stays: a kernel would need the restart that the demo has not. */
function planOf(h: Host, security: boolean) {
    const wanted = pending(h).filter((p) => !security || p.security);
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
    const { report } = planOf(h, !!request.security_only);
    const text = `${managerOf(h)}: ${report.updated} to upgrade, 0 to install, 0 to remove, ${report.held!.length} held back.\n`;
    return { state: "succeeded", packages: { ...report, log: text } };
};

const installOn: Work = async (h, request, row) => {
    step(row, "installing");
    const { packages, report } = planOf(h, !!request.security_only);
    for (const p of packages) {
        await wait(40);
        report.log += line(h, p);
        install(p);
        changed();
    }
    step(row, "collecting");
    collectNow(h);
    return { state: "succeeded", packages: { ...report, restart: waitsForRestart(h) ? "needed" : "not_needed" } };
};

/** On how many hosts there is something to install. */
const found = (task: Task) => task.hosts.filter((row) => row.state === "succeeded" && row.packages?.changes?.length);

export const packageUpdateRoutes: Routes = {
    [`POST ${P}/package_updates/check`]: async (c) => {
        const { agent_ids: agents, security_only, selector } = await c.json<api.PackageCheck>();
        const hosts = fleet.filter((h) => agents.includes(h.agentID));
        return viewOf(addTask(world.visitor, hosts, { kind: "package_check", title: titleOf(security_only), request: { security_only }, selector, work: check }));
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
        const security_only = !!task.request?.security_only;
        return viewOf(addTask(world.visitor, hosts, { kind: "package_install", title: titleOf(security_only), request: { security_only, check_id, restart }, selector: task.selector, work: installOn }));
    },
};
