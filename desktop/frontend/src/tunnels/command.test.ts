import { expect, it } from "vitest";

import { forwardCommand, forwardFlag, parseTarget, usualPort } from "./command";

it("reads a target", () => {
    expect(parseTarget(" db.internal:5432 ")).toEqual({ host: "db.internal", port: 5432 });
    expect(parseTarget("[fd00::1]:443")).toEqual({ host: "[fd00::1]", port: 443 });
    expect(parseTarget("host:80")).toEqual({ host: "localhost", port: 80 });
    for (const bad of ["", "db", "db:0", "db:65536", "fd00::1:443", "a b:1", "$(id):1", "db:1;id", "10.0.0.0/8:22"]) {
        expect(parseTarget(bad), bad).toBeNull();
    }
});

it("writes the command", () => {
    const at = (port: number) => usualPort("ports", { host: "db", port });
    expect([at(5432), at(443), at(80), usualPort("ports", null), usualPort("socks", null)]).toEqual(["5432", "8443", "8080", "", "1080"]);
    expect(forwardCommand(forwardFlag("ports", { host: "db", port: 5432 }, "5432"), "https://p.example")).toBe("platypus-cli forward -L 5432:db:5432 --server https://p.example");
    expect(forwardCommand(forwardFlag("socks", null, "1080"), "https://p.example", "ca.pem")).toBe(
        "platypus-cli forward -D 1080 --server https://p.example --ca ca.pem",
    );
    expect(forwardFlag("ports", { host: "[fd00::1]", port: 443 }, "8443")).toBe('-L "8443:[fd00::1]:443"');
    expect([forwardFlag("ports", null, "80"), forwardFlag("socks", null, "0")]).toEqual(["", ""]);
});
