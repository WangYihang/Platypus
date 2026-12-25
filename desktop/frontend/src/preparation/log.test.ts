import { expect, it } from "vitest";

import { logText, ownLine, pluginLines, preparationLines } from "./log";
import { START, plugin, preparation, round } from "./testing";

it("the log has what was done with each plugin, by time", () => {
    const failed = { state: "failed", code: "extract_failed", error: "write x: no space left on device" } as const;
    const p = preparation({
        rounds: [
            round({ id: "r2", kind: "upgrade", started_at: START + 60_000 }),
            round({ state: "failed", ended_at: START + 2000, elapsed_ms: 2000, failed: 1 }),
        ],
        plugins: [
            plugin("p", failed),
            plugin("p", { ...failed, attempt: 2, started_at: START + 1000, received_at: START + 1500, ended_at: START + 1900 }),
            plugin("q", { round: "r2", started_at: START + 60_010, received_at: undefined, ended_at: undefined, state: "downloading" }),
        ],
    });
    const lines = preparationLines(p);
    expect(lines.map((l) => l.step)).toEqual(["began", "downloaded", "failed", "resumed", "downloaded", "failed", "partly", "began", "downloading"]);
    expect(lines[2]).toMatchObject({ reason: "the host has no free disk space.", detail: "extract_failed: write x: no space left on device", ms: 200 });
    expect(logText(lines).split("\n")[1]).toMatch(/^2026-12-2\d \d\d:14:05\.5 {2}Downloaded {2}p {2}1\.0\.0 {2}1000 B {2}0\.1s$/);
});

it("a plugin that did not arrive and one that is being installed", () => {
    const steps = (over: object) => preparationLines(preparation({ rounds: [round()], plugins: [plugin("p", over)] })).map((l) => l.step);
    expect(steps({ received_at: undefined, state: "failed", code: "not_sent" })).toEqual(["began", "failed"]);
    expect(steps({ ended_at: undefined, state: "installing" })).toEqual(["began", "downloaded", "installing"]);
});

it("a line that a plugin wrote, and what was done with that plugin alone", () => {
    const line = ownLine({ time: new Date(START).toISOString(), level: "warn", source: "plugin", plugin: "p", message: "no access to /etc/shadow", attrs: { uid: "998" } });
    expect(line).toEqual({ at: START, step: "warn", text: "no access to /etc/shadow uid=998" });
    expect(logText([line])).toMatch(/ {2}Warning {2}no access to \/etc\/shadow uid=998$/);
    expect(pluginLines(preparation({ plugins: [plugin("p"), plugin("q")] }), "p").map((l) => l.step)).toEqual(["downloaded", "installed"]);
});
