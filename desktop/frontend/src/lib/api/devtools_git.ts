import type { Severity } from "./hosts";
import { auditAPI } from "./audits";

/** One version of a runtime or tool (#452), as in internal/devtools. */
export interface DeveloperTool {
    tool: string;
    // Empty when no file says it: the tool was not started.
    version: string;
    // The program, or the directory of the version.
    path: string;
    // package, directory, program or a version manager.
    source: string;
    package?: string;
    package_version?: string;
    arch?: string;
    // Whose home it is in, empty for the system.
    user: string;
    // The plain name leads here.
    default: boolean;
}

export const developerTools = auditAPI<DeveloperTool>("developer-tools", "items");

/** A Git repository (#448), as in internal/gitrepos. Git was not run. */
export interface GitRepository {
    type: "normal" | "bare" | "worktree";
    path: string;
    // The repository a worktree belongs to.
    main?: string;
    user: string;
    // Empty when no account has the uid.
    owner: string;
    uid?: number;
    mode: number;
    // Empty when a commit is checked out and no branch.
    branch: string;
    commit: string;
    upstream?: string;
    // Missing when it is not known.
    in_sync?: boolean;
    state?: string;
    // The server has no credential of a remote, only that there is one.
    remotes: { name: string; url: string; credential: boolean }[];
    traits: string[];
    changed_unix?: number;
    fetched_unix?: number;
    flags: { flag: string; severity: Severity }[];
}

export const gitRepositories = auditAPI<GitRepository>("git-repositories", "items");
