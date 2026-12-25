import type { MCPInfo } from "./api/mcp";
import { getSession } from "./auth";
import { defaultServerURL } from "./servers";

// What a program on the user's own machine needs to reach the server.

/** The name under which the server's CA is saved. */
export const CA_FILE = "platypus-ca.pem";

/** The server's address, without a slash at the end. */
export const addressForClients = (info: Pick<MCPInfo, "url">): string =>
    info.url?.replace(/\/+$/, "") || pageAddress();

/** The address that this page talks to. A server may have several; a code works
 *  with the one of the page that gave it, so the command names that. */
export const pageAddress = (): string => (getSession()?.serverURL || defaultServerURL()).replace(/\/+$/, "");

/** A code with the server it is for: platypus-cli sends it to no other. */
export const codeWithServer = (code: string): string => `${new URL(pageAddress()).host}/${code}`;

export const loginCommand = (info: Pick<MCPInfo, "ca_pem">): string =>
    `platypus-cli login ${pageAddress()}${info.ca_pem ? ` --ca ${CA_FILE}` : ""}`;

/** Writes the hosts of a project into the SSH configuration (#669). */
export const sshSetupCommand = (projectSlug: string): string => `platypus-cli ssh setup --project ${projectSlug}`;

/** ssh to a host by its name, or nothing if setup leaves that out. */
export const sshCommand = (host: string): string | undefined => (/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(host) ? `ssh ${host}` : undefined);
