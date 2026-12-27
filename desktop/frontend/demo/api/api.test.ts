import { describe, expect, it, vi } from "vitest";

import "../worlds/shop/open";

import type * as api from "@/lib/api/schema.gen";

import { Shell } from "../shell/shell";
import type { Host } from "../world/host";
import { pending } from "../world/packages";
import { fleet, hostByID } from "../world/world";
import { page } from "./pages";
import { routes } from "./routes";
import { SERVER, serve } from "./server";

const PROJECT = "/api/v1/projects/office";
const fetch = serve(routes);
const get = async <T>(path: string, init?: RequestInit) => (await fetch(`${SERVER}${PROJECT}${path}`, init)).json() as Promise<T>;
const openAlerts = async () => (await get<api.AlertsPage>("/alerts?state=open")).alerts.map((a) => `${a.hostname} ${a.kind}`);

describe("the pages agree with the host", () => {
    it("closes what is said of mail-01 once sshd takes no passwords", async () => {
        const mail = hostByID("host-mail-01")!;
        expect(await openAlerts()).toContain("mail-01 file_changed");
        expect((await get<api.HostSSHAudit>("/hosts/host-mail-01/ssh-audit")).findings).toHaveLength(1);
        const { changes } = await get<api.FileChanges>("/hosts/host-mail-01/file-integrity/changes");
        const diff = await get<api.FileDiff>(`/hosts/host-mail-01/file-integrity/changes/${changes[0]!.id}/diff`);
        expect(diff.lines.filter((l) => l.op !== " ").map((l) => l.op + l.text)).toEqual(["-PasswordAuthentication no", "+PasswordAuthentication yes"]);

        mail.files.write("/etc/ssh/sshd_config", "Port 22\nPermitRootLogin prohibit-password\nPasswordAuthentication no\nX11Forwarding no\n");
        expect((await get<api.HostSSHAudit>("/hosts/host-mail-01/ssh-audit")).findings).toHaveLength(0);
        expect(await openAlerts()).not.toContain("mail-01 file_changed");
    });

    it("closes the alerts of a rule that is switched off, and opens them again", async () => {
        const turn = (enabled: boolean) => get("/alert_rules/rule-usage_high", { method: "PATCH", body: JSON.stringify({ enabled }) });
        expect(await openAlerts()).toContain("files-01 usage_high");
        await turn(false);
        expect(await openAlerts()).not.toContain("files-01 usage_high");
        await turn(true);
        expect(await openAlerts()).toContain("files-01 usage_high");
    });

    it("has a recording that can be played for each visit through Platypus", async () => {
        const { items } = await get<api.RecordingPage>("/recordings");
        expect(items).toHaveLength(fleet.flatMap((h) => h.visits.filter((v) => v.via === "platypus")).length);
        for (const { id, frame_count } of items) {
            const [head, ...frames] = (await (await fetch(`${SERVER}${PROJECT}/recordings/${id}/cast`)).text()).trim().split("\n").map((l) => JSON.parse(l) as [number]);
            expect(head).toMatchObject({ version: 2 });
            expect(frames).toHaveLength(frame_count);
            expect(frames.map(([at]) => at)).toEqual(frames.map(([at]) => at).sort((a, b) => a - b));
        }
    });

    it("keeps what the visitor does", async () => {
        await get("/agents/agent-web-01/fs/mkdir?path=/srv/new", { method: "POST" });
        const { items } = await get<api.ListActivitiesResponse>("/activities?category=file&limit=1");
        expect(items[0]).toMatchObject({ action: "file.mkdir", actor_name: "ada", target_label: "web-01", meta: { path: "/srv/new" } });
    });
});

const finished = (id: string) => vi.waitFor(async () => {
    const task = await get<api.BulkTaskView>(`/bulk_tasks/${id}`);
    expect(task.state).toBe("finished");
    return task;
}, { timeout: 5000 });

describe("one command on many hosts", () => {
    const run = (hosts: Host[], command: string) => get<api.BulkTaskView>("/agents/bulk/exec", { method: "POST", body: JSON.stringify({ agent_ids: hosts.map((h) => h.agentID), command, shell: true }) });

    it("runs in the shell of each, and says which have no such command or do not answer", async () => {
        const { id } = await run(fleet, "docker ps -q");
        expect(await finished(id)).toMatchObject({ hosts: 13, counts: { succeeded: 3, failed: 9, offline: 1 }, codes: { "failed:exit_nonzero": 9 } });
        const { hosts } = await get<api.BulkTaskHostsResponse>(`/bulk_tasks/${id}/hosts?state=succeeded`);
        expect(hosts.map((h) => h.hostname)).toEqual(["web-01", "web-02", "api-01"]);
    });

    it("finds the host that has the old version", async () => {
        const { id } = await run(fleet.filter((h) => h.facts.role === "web"), "curl -s http://127.0.0.1:3000/version");
        await finished(id);
        const { hosts } = await get<api.BulkTaskHostsResponse>(`/bulk_tasks/${id}/hosts`);
        expect(hosts.map((h) => h.output)).toEqual(['{"version":"2.14.0"}', '{"version":"2.13.2"}']);
    });
});

it("deletes many files as a task, and says which stayed", async () => {
    const { files } = hostByID("host-web-01")!;
    for (const name of ["a", "b"]) files.mkdir(`/srv/gone/${name}`, { parents: true });
    const { id } = await get<api.BulkTaskView>("/agents/agent-web-01/fs/delete", { method: "POST", body: JSON.stringify({ paths: ["/srv/gone/a", "/srv/none", "/srv/gone/b"] }) });
    await vi.waitFor(async () => expect((await get<api.BulkTaskView>(`/bulk_tasks/${id}`)).counts).toEqual({ failed: 1 }), 5000);
    expect((await get<api.BulkTaskHostResponse>(`/bulk_tasks/${id}/hosts/0`)).removed).toMatchObject({ done: 2, left: 1, failures: [{ path: "/srv/none" }] });
    expect([...files.dir("/srv/gone").entries]).toEqual([]);
});

describe("a report", () => {
    const make = async (options: object) => {
        const id = crypto.randomUUID();
        await get("/hosts/host-api-01/reports", { method: "POST", body: JSON.stringify({ id, commands: false, values: false, ...options }) });
        await finished(id);
        return (await get<api.HostReportsPage>("/hosts/host-api-01/reports")).reports.find((r) => r.id === id)!;
    };
    const read = async (id: string, format: string) => (await fetch(`${SERVER}${PROJECT}/hosts/host-api-01/reports/${id}?format=${format}`)).text();

    it("has only the chosen sections, and commands only when asked for", async () => {
        const without = await make({ sections: ["processes", "history"] });
        expect(without.sections).toEqual(["history", "processes"]);
        expect(await read(without.id, "json")).not.toContain("containerd.sock");
        expect(await read((await make({ commands: true })).id, "json")).toContain("containerd.sock");
    });

    it("is a page on which text from the host is text", async () => {
        hostByID("host-api-01")!.note = "<img src=x onerror=alert(1)>";
        const page = await read((await make({ commands: true, values: true })).id, "html");
        expect(page).toContain("[redacted]");
        expect(page).toContain("&lt;img src=x onerror=alert(1)&gt;");
        expect(page).not.toMatch(/<img|<script|undefined|\[object/);
    });
});

describe("what stands in several places", () => {
    it("has the backup of files-01 good again after one that worked", async () => {
        const state = async () => (await get<api.HostBackups>("/hosts/host-files-01/backups")).backups[0]!.state;
        const files = hostByID("host-files-01")!;
        const shell = new Shell(files, { write: () => {}, columns: 0 });
        files.files.remove("/srv/backup/old", { recursive: true });
        await shell.run("systemctl start backup", new AbortController().signal);
        expect(await state()).toBe("good");
        expect(await openAlerts()).not.toContain("files-01 backup_problem");
    });

    it("has no update waiting after apt upgrade, but for the kernel", async () => {
        const audit = () => get<{ findings: api.InventoryFinding[] }>("/hosts/host-db-02/package-audit");
        expect((await audit()).findings[0]!.evidence).toBe("57 security updates");
        await new Shell(hostByID("host-db-02")!, { write: () => {}, columns: 0 }).run("apt upgrade", new AbortController().signal);
        expect(pending(hostByID("host-db-02")!).map((p) => p.name)).toEqual(["linux-image-amd64"]);
        expect((await audit()).findings[0]!.evidence).toBe("1 security updates");
    });

    it("compares two hosts, those rows first in which they differ", async () => {
        const { rows, counts } = await get<api.Comparison>("/inventory/compare?section=ssh&host=host-web-01&host=host-files-01");
        expect(counts).toMatchObject({ missing: 0, unknown: 0 });
        expect(rows.map((r) => r.status)).toEqual(rows.map((r) => r.status).sort());
    });

    it("no two machines have the same address of the card", async () => {
        const { machines } = await get<api.NetworkMachines>("/network-machines?limit=100");
        expect(new Set(machines.map((m) => m.mac)).size).toBe(machines.length);
        expect(machines.length).toBeGreaterThan(fleet.length);
    });
});

it("no two hosts were started or installed at the same time", () => {
    for (const of of [fleet.map((h) => h.facts.bootedAt), fleet.map((h) => h.facts.installedAt)]) {
        expect(new Set(of.map((at) => at % 3600)).size).toBe(fleet.length);
    }
});

it("gives a list in pages", () => {
    const query = (text: string) => new URLSearchParams(text);
    expect(page([1, 2, 3], query("limit=2"))).toEqual({ items: [1, 2], total: 3, next_cursor: "2" });
    expect(page([1, 2, 3], query("limit=2&cursor=2"))).toEqual({ items: [3], total: 3 });
});
