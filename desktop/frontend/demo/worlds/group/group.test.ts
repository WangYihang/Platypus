import { expect, it, vi } from "vitest";

import "./open";

import type * as api from "@/lib/api/schema.gen";

import { failedServices } from "../../api/collected";
import { routes } from "../../api/routes";
import { latestFindings, scanRoutes } from "../../api/scans";
import { serve, SERVER } from "../../api/server";
import { world } from "../../world/current";
import { catchUp } from "../../world/live";
import { now } from "../../world/time";
import { fleet, hostsIn } from "../../world/world";
import { openShell } from "../../shell/open";
import { NEW_VERSION, OLD_VERSION } from "./events";
import { OLD_BACKUP } from "./plant";

const named = (name: string) => fleet.find((h) => h.facts.name === name)!;
function on(name: string) {
    const host = named(name);
    let output = "";
    const shell = openShell(host, { write: (text) => (output += text), columns: 0 });
    return { host, run: async (line: string) => ((output = ""), await shell.run(line, new AbortController().signal), output) };
}

it("has three projects, each with hosts of its own", () => {
    expect(["centre", "plant", "commerce"].map((p) => hostsIn(p).length)).toEqual([6, 6, 6]);
    expect(new Set(fleet.map((h) => h.id)).size).toBe(18);
    expect(fleet.flatMap(failedServices).map((s) => s.name)).toEqual(["backup.service"]);
});

it("tells the same of the disk that fills up on both pages and in the alert", async () => {
    const [ask, at] = [serve(routes), `${SERVER}/api/v1/projects/plant`];
    const get = async <T>(path: string) => (await ask(at + path)).json() as Promise<T>;
    const { id } = named("mes-01");
    const { disk_forecasts: found } = await get<api.HostMetrics>(`/hosts/${id}/metrics?since=0&until=3600`);
    expect(found).toEqual([{ mountpoint: "/var/lib/pgsql", full_on: expect.stringMatching(/^\d{4}-\d\d-\d\d$/), used_percent: expect.any(Number), growth_per_day: expect.any(Number) }]);
    const { file_systems = [] } = await get<api.HostDiskSpace>(`/hosts/${id}/disk-space`);
    expect(file_systems.flatMap((fs) => fs.forecast ?? [])).toEqual(found);
    const preview = await ask(`${at}/alert_rules/preview`, { method: "POST", body: JSON.stringify({ kind: "disk_filling", params: { within_days: 14 } } satisfies api.AlertRulePreviewRequest) });
    const { examples } = (await preview.json()) as api.Preview;
    expect(examples).toContainEqual(expect.objectContaining({ hostname: "mes-01", title: `Disk /var/lib/pgsql will be full around ${found[0]!.full_on}` }));
});

it("frees the disk of the drawings, and the backup works again", async () => {
    const { host, run } = on("files-01");
    await run(`rm ${OLD_BACKUP}`);
    await run("systemctl start backup");
    expect(host.service("backup")).toMatchObject({ state: "inactive", exitCode: 0 });
});

it("starts the collection of the second line, and its data comes again", async () => {
    const { host, run } = on("line-02");
    const log = () => run("Get-Content C:\\ProgramData\\LineCollector\\collector.log");
    expect((await log()).trim()).toMatch(/collector stopped$/);
    expect(await run("Get-Service LineCollector")).toContain("Stopped");
    await run("Start-Service LineCollector");
    catchUp([host], now() + 120);
    expect((await log()).trim()).toMatch(/line=2 station=\d records=\d+ sent to mes-01:8090 in \d+ms$/);
});

it("knows which stories are solved", async () => {
    const open = () => world.stories.filter((s) => !s.solved(named(s.host))).map((s) => s.host);
    expect(open()).toEqual(["jump-01", "web-02"]);
    await on("jump-01").run("sed -i 's/PasswordAuthentication yes/PasswordAuthentication no/' /etc/ssh/sshd_config");
    await on("web-02").run(`cd /srv/mall && sed -i 's/${OLD_VERSION}/${NEW_VERSION}/' compose.yaml && docker compose pull -q && docker compose up -d`);
    expect(await on("web-02").run("curl -s http://127.0.0.1:3000/version")).toBe(`{"version":"${NEW_VERSION}"}\n`);
    expect(open()).toEqual([]);
});

it("ends the finding of the automatic logon", async () => {
    const { host, run } = on("line-02");
    expect(latestFindings(host).map((f) => f.id)).toEqual(["windows.autologon.password"]);
    await run('Remove-ItemProperty "HKLM:\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\Winlogon" -Name DefaultPassword');
    vi.useFakeTimers({ toFake: ["setTimeout"] });
    await serve(scanRoutes)(`${SERVER}/api/v1/projects/plant/hosts/${host.id}/security-scan`, { method: "POST" });
    await vi.runAllTimersAsync();
    vi.useRealTimers();
    expect(latestFindings(host)).toEqual([]);
});
