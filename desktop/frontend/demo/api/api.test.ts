import { describe, expect, it } from "vitest";

import type * as api from "@/lib/api/schema.gen";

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
