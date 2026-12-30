// A host that only lets itself be looked at (#710). Its agent refuses the
// rest whatever the server asks: this decides only what to offer.

import { t } from "@/i18n";

import type { Access, Permission } from "./permissions";

/** Ends it, on the host itself. */
export const lookOnlyOff = (os?: string) => `${os === "windows" ? "" : "sudo "}platypus-agent look-only off`;

// What such a host refuses. files:read is not among them, although it does
// not give the contents of files: how full its disks are needs it as well.
const REFUSED: ReadonlySet<Permission> = new Set<Permission>([
    "desktops:open",
    "files:delete",
    "files:write",
    "hosts:exec",
    "plugins:manage",
    "tunnels:open",
]);

/** What the caller may do on this host: what it refuses, nobody may. */
export function accessOnHost(access: Access, host?: { look_only: boolean }): Access {
    if (!host?.look_only) return access;
    return {
        ...access,
        can: (...anyOf) => access.can(...anyOf.filter((p) => !REFUSED.has(p))),
        need: (p) => (REFUSED.has(p) ? t("common:lookOnly.why") : access.need(p)),
    };
}

/** What to say of an error that such a host answered; nothing if it is another one. */
export const lookOnlyRefusal = (error?: string) => (error?.includes("host_look_only") ? t("common:lookOnly.refused") : undefined);
