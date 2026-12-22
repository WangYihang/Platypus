import { describe, expect, it } from "vitest";

import { happened, recordedSince, viewOf } from "./changes";

const unix = (...at: [number, number, number, number, number]) => new Date(...at).getTime() / 1000;
const NOW = new Date(2026, 4, 3, 18, 0);

describe("changes", () => {
    it("say between which collections it happened", () => {
        const seen_at_unix = unix(2026, 4, 3, 10, 0);
        expect(happened({ after_at_unix: unix(2026, 4, 3, 9, 0), seen_at_unix }, NOW)).toBe("Between 09:00 and 10:00 today");
        expect(happened({ after_at_unix: unix(2026, 4, 2, 9, 0), seen_at_unix }, NOW)).toBe("Between 2 May, 09:00 and 10:00 today");
        expect(happened({ after_at_unix: unix(2026, 4, 1, 9, 0), seen_at_unix: unix(2026, 4, 1, 10, 0) }, NOW)).toBe("Between 09:00 and 10:00 on 1 May");
        expect(happened({ seen_at_unix }, NOW)).toBe("Seen 10:00 today, may be older");
    });

    it("lead to the view that has the item", () => {
        expect(viewOf({ kind: "autostart", place: "/etc/cron.d/a b" })).toBe("autostart?q=%2Fetc%2Fcron.d%2Fa%20b");
        expect(viewOf({ kind: "ssh_audit", place: "/etc/ssh/sshd_config" })).toBe("ssh");
        expect(viewOf({ kind: "containers" })).toBe("containers");
    });

    it("say since when they are recorded", () => {
        expect(recordedSince({ autostart: unix(2026, 4, 1, 8, 0) })).toBe("Recorded: Autostart since 1 May 2026. Not collected yet: Containers, Environment, SSH.");
        expect(recordedSince({})).toBe("Not collected yet: Autostart, Containers, Environment, SSH.");
    });
});
