import { expect, it } from "vitest";

import { viewOf } from "./changes";

it("changes lead to the view that has the item", () => {
    expect(viewOf({ kind: "autostart", place: "/etc/cron.d/a b" })).toBe("autostart?q=%2Fetc%2Fcron.d%2Fa%20b");
    expect(viewOf({ kind: "ssh_audit", place: "/etc/ssh/sshd_config" })).toBe("ssh");
    expect(viewOf({ kind: "network_security", place: "22" })).toBe("network-security");
    expect(viewOf({ kind: "containers" })).toBe("containers");
});
