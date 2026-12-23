// Typed wrappers over /api/v1. Domain-split so the file layout matches the
// server's handler_*_v2.go grouping; this barrel re-exports everything so
// callers can keep `import { X } from "../lib/api"`.

export * from "./paging";
export * from "./projects";
export * from "./hosts";
export * from "./host_annotations";
export * from "./config_audit";
export * from "./resumable_jobs";
export * from "./users";
export * from "./settings";
export * from "./server";
export * from "./enrollment";
export * from "./enrollment_presets";
export * from "./project_secrets";
export * from "./account";
export * from "./rbac";
export * from "./install";
export * from "./activities";
export * from "./topology";
export * from "./recordings";
export * from "./marketplace";
export * from "./mcp";
export * from "./agent_upgrades";
export * from "./bulk";
export * from "./inventory_search";
export * from "./inventory_views";
export * from "./inventory_changes";
export * from "./file_integrity";
export * from "./timeline";
export * from "./inventory_compare";
export * from "./host_report";
export * from "./ssh_audit";
export * from "./autostart";
export * from "./audits";
export * from "./hardware";
export * from "./services";
export * from "./backups";
export * from "./devtools_git";
export * from "./disk_space";
export * from "./network_machines";
export * from "./problems";
export * from "./containers";
export * from "./auth_events";
export * from "./listeners";
export * from "./alerts";
export * from "./inspections";
