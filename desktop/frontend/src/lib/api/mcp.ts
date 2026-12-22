import { authJSON } from "../auth";

// What the server offers AI agents over MCP, and how much of it the
// caller may hand on to one.

export interface MCPPermission {
    slug: string;
    resource: string;
    description: string;
    // The caller's role includes it somewhere.
    held: boolean;
    // The server setting the tools behind it need, and whether it is on.
    setting?: string;
    on: boolean;
}

export type MCPPresetID = "look" | "read" | "run";

export interface MCPInfo {
    enabled: boolean;
    // Set when the server has a --web-url of its own.
    url?: string;
    // The certificate to trust, when clients do not trust the server's by
    // themselves.
    ca_pem?: string;
    settings: { exec: boolean; actions: boolean; secret_values: boolean };
    permissions: MCPPermission[];
    // From least to most access; each includes the one before.
    presets: { id: MCPPresetID; scopes: string[] }[];
}

export async function getMCPInfo(): Promise<MCPInfo> {
    return authJSON<MCPInfo>("/api/v1/account/mcp");
}
