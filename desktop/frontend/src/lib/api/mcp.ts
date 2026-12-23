import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// What the server offers AI agents over MCP, and how much of it the
// caller may hand on to one.

export type MCPPermission = api.McpPermission;

export type MCPPresetID = api.McpPreset["id"];

export type MCPInfo = api.McpInfoResponse;

export async function getMCPInfo(): Promise<MCPInfo> {
    return authJSON<MCPInfo>("/api/v1/account/mcp");
}
