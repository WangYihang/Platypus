// Bulk command exec across a project's agents (#502). Mirrors
// internal/api/handler_bulk_exec_v2.go.
//
// The command goes to exactly agent_ids; selector only records in the
// activity log how they were chosen (e.g. "tag:env=prod"). The server
// takes at most 500 agents, runs the command for at most 5 minutes
// (30 s by default) and clips each host's stdout and stderr to 16 KiB.

import { authJSON } from "../auth";

export interface BulkExecRequest {
    agent_ids: string[];
    /** Program to run; not a shell line (use "sh" with ["-c", line]). */
    command: string;
    args?: string[];
    cwd?: string;
    timeout_ms?: number;
    selector?: string;
}

/**
 * One agent's outcome. ok means the agent ran the command and replied,
 * whatever its exit code; error is set otherwise, and starts with
 * "agent_offline:" for an agent that was not connected.
 */
export interface BulkExecResult {
    agent_id: string;
    ok: boolean;
    exit_code?: number;
    /** Base64, as Go encodes []byte. */
    stdout?: string;
    stderr?: string;
    stdout_truncated?: boolean;
    stderr_truncated?: boolean;
    /** Size of the full output before clipping. */
    stdout_bytes?: number;
    stderr_bytes?: number;
    error?: string;
}

export interface BulkExecResponse {
    results: BulkExecResult[];
}

/** Server-side bounds of a bulk call. */
export const MAX_BULK_AGENTS = 500;
export const BULK_EXEC_DEFAULT_TIMEOUT_S = 30;
export const BULK_EXEC_MAX_TIMEOUT_S = 300;

export async function bulkExec(projectID: string, body: BulkExecRequest): Promise<BulkExecResponse> {
    const r = await authJSON<BulkExecResponse>(
        `/api/v1/projects/${encodeURIComponent(projectID)}/agents/bulk/exec`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(body),
        },
    );
    return { results: r.results ?? [] };
}
