import { expect, it, vi } from "vitest";

import "../worlds/shop/open";

import { latestFindings, scanRoutes } from "../api/scans";
import { fileRoutes } from "../api/files";
import { SERVER, serve } from "../api/server";
import { fleet } from "../world/world";
import { openShell } from "./open";

const never = new AbortController().signal;

function on(name: string) {
    const host = fleet.find((h) => h.facts.name === name)!;
    let output = "";
    const shell = openShell(host, { write: (text) => (output += text), columns: 0 });
    return { host, shell, run: async (line: string) => ((output = ""), await shell.run(line, never), output) };
}

it("finds, filters and changes in PowerShell what the pages show", async () => {
    const { host, shell, run } = on("win-office");
    expect(shell.prompt).toBe("PS C:\\Windows\\System32> ");
    expect(await run("Get-Service | Where-Object Name -like *SQL* | Select-Object Name,Status")).toContain("MSSQL$BOOKS    Running");
    expect(await run("cd C:\\Accounting; (nothing)")).toContain("is not recognized");
    expect(await run("ls Scans | measure")).toContain("not recognized");
    expect(await run("gc Scans\\README.txt")).toContain("SMBv1");
    expect(await run("gc nothing.txt")).toContain("Cannot find path 'C:\\Accounting\\nothing.txt'");
    await run("Stop-Service Spooler");
    expect(host.service("Spooler")?.state).toBe("inactive");
});

it("closes the finding of the story", async () => {
    const { host, run } = on("win-office");
    const fetch = serve({ ...scanRoutes, ...fileRoutes });
    const url = `${SERVER}/api/v1/projects/office`;
    expect(latestFindings(host).map((f) => f.id)).toEqual(["windows.smb1.server_on"]);
    await run("Set-SmbServerConfiguration -EnableSMB1Protocol $false");
    vi.useFakeTimers({ toFake: ["setTimeout"] });
    await fetch(`${url}/hosts/${host.id}/security-scan`, { method: "POST" });
    await vi.runAllTimersAsync();
    vi.useRealTimers();
    expect(latestFindings(host)).toEqual([]);
    const { entries } = (await (await fetch(`${url}/agents/${host.agentID}/fs/list?path=${encodeURIComponent("C:\\Accounting\\")}`)).json()) as { entries: { name: string }[] };
    expect(entries.map((e) => e.name)).toEqual(["Backup", "Invoices", "Scans"]);
});

it("is a shell without the commands of Linux on a Mac", async () => {
    const { shell, run } = on("mac-design");
    expect(shell.prompt).toBe("root@mac-design ~ # ");
    expect(await run("sw_vers | head -n 1")).toContain("macOS");
    expect(await run("systemctl")).toBe("zsh: systemctl: command not found\n");
});

it("sorts processes by their time on the CPU, as every administrator does first", async () => {
    const { run } = on("win-office");
    const rows = (await run("Get-Process | Sort-Object CPU -Descending | Select-Object -First 5")).trim().split("\n").slice(-5).map((l) => l.trim().split(/\s+/));
    const times = rows.map((r) => Number(r[1]));
    expect(times).toEqual([...times].sort((a, b) => b - a));
    expect(rows.map((r) => r.at(-1)).slice(0, 2)).toEqual(["sqlservr", "server"]);
    expect(await run("Get-Process winlogon | Where-Object CPU -gt 100")).not.toContain("winlogon");
});
