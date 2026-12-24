// What a Linux host has beside the files and services of ../base.ts.

import { clock } from "../clock";
import type { Talk } from "../contract";
import { plantFirewall } from "../firewall";
import { type Host, asText } from "../host";
import { waitsForRestart } from "../packages";
import { plantSources } from "../sources";
import { plant, withMeta } from "../spec";
import { HOUR, MINUTE } from "../time";

export { baseFiles as files, baseServices as services } from "../base";

export function after(host: Host, index: number) {
    plantSources(host);
    plantFirewall(host);
    if (waitsForRestart(host)) plant(host.files, "/run", { "reboot-required": withMeta({ at: clock(9, "06:21:00", "UTC") + index * 197 }, "*** System restart required ***\n") });
}

export const end = (host: Host) => plant(host.files, host.syslog, withMeta({ days: 0 }, host.journal.filter((l) => l.unit !== host.sshd).slice(-60).map((l) => asText(host, l)).join("")));

/** Every distribution has this job, at 17 minutes past the hour. */
export const talks = ({ facts }: Host): Talk[] => [{ by: facts.system.family === "rhel" ? "crond" : "cron", every: HOUR, after: 17 * MINUTE + 1, steady: true, say: () => "(root) CMD (cd / && run-parts --report /etc/cron.hourly)" }];
