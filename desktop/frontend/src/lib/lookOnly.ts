// A host that only lets itself be looked at (#710). Its agent refuses the
// rest whatever the server asks: this decides only what to offer.

import { t } from "@/i18n";

import type { Access, Permission } from "./permissions";

/** The host that something about the mode is said of; of a new one little is known. */
export interface LookOnlyHost {
    os?: string;
    /** Who runs its agent. */
    current_user?: string;
}

/** Someone other than root runs the agent: it is in the home of that user. */
export const ownAgentUser = ({ os, current_user: user }: LookOnlyHost) => (os !== "windows" && user && user !== "root" ? user : undefined);

/** Ends it, on the host itself. The install command puts the agent there; it is not in the PATH. */
export function lookOnlyOff(host: LookOnlyHost): string {
    if (host.os === "windows") return '& "$env:ProgramFiles\\Platypus\\platypus-agent.exe" look-only off; Restart-Service platypus-agent';
    const off = ".platypus/agent/bin/platypus-agent look-only off";
    return ownAgentUser(host) ? `~/${off}` : `sudo -H sh -c '~root/${off}'`;
}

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

/** Of the kinds of inventory, those that such a host does not refuse. */
export const collectedKinds = <K extends string>(kinds: K[] | undefined, host: { look_only: boolean; os?: string }) =>
    host.look_only ? kinds?.filter((k) => host.os !== "windows" && k !== "environment") : kinds;

/** A place that a collection may not read on such a host; what comes before says which. */
const PLACE = /host_look_only: path not readable.*$/;

/** What to say of an error that such a host answered; nothing if it is another one. */
export function lookOnlyRefusal(error?: string) {
    if (!error?.includes("host_look_only")) return undefined;
    return PLACE.test(error) ? error.replace(PLACE, t("common:lookOnly.notRead")) : t("common:lookOnly.refused");
}
