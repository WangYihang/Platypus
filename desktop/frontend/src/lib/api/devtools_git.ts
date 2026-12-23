import { auditAPI } from "./audits";
import type * as api from "./schema.gen";

/** One version of a runtime or tool (#452), as in internal/devtools. */
export type DeveloperTool = api.Tool;

export const developerTools = auditAPI<DeveloperTool>("developer-tools", "items");

/** A Git repository (#448), as in internal/gitrepos. Git was not run. */
export type GitRepository = api.GitreposRepository;

export const gitRepositories = auditAPI<GitRepository>("git-repositories", "items");
