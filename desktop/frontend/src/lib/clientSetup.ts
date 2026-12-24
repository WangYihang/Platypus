import type { MCPInfo } from "./api/mcp";
import { getSession } from "./auth";
import { defaultServerURL } from "./servers";

// What a program on the user's own machine needs to reach the server.

/** The name under which the server's CA is saved. */
export const CA_FILE = "platypus-ca.pem";

/** The server's address, without a slash at the end. */
export const addressForClients = (info: Pick<MCPInfo, "url">): string =>
    (info.url || getSession()?.serverURL || defaultServerURL()).replace(/\/+$/, "");

export const loginCommand = (info: Pick<MCPInfo, "url" | "ca_pem">): string =>
    `platypus-cli login ${addressForClients(info)}${info.ca_pem ? ` --ca ${CA_FILE}` : ""}`;
