// All query keys. Pages build them here, so that an invalidation matches the key of the
// query.

import type { ListProjectFindingsOpts } from "./api";

export const qk = {
    // --- Before anyone signed in ----------------------------------
    authInfo: (url: string) => ["authInfo", url] as const,
    serverVersion: (url: string) => ["serverVersion", url] as const,
    // --- Hosts / sessions / processes -----------------------------
    hosts: (projectId: string) =>
        ["hosts", projectId] as const,
    // Below the host list: what reloads it reloads these too.
    hostPages: (projectId: string, query: object) =>
        ["hosts", projectId, "pages", query] as const,
    hostsNamed: (projectId: string, text: string) =>
        ["hosts", projectId, "named", text] as const,
    hostSuggestions: (projectId: string, word: string) =>
        ["hosts", projectId, "suggestions", word] as const,
    hostFilters: (projectId: string) =>
        ["hosts", projectId, "filters"] as const,
    hostPlaces: (projectId: string) =>
        ["hosts", projectId, "places"] as const,
    hostSummary: (projectId: string) =>
        ["hosts", projectId, "summary"] as const,
    // The ids of those that are offline, for the tabs.
    hostsAway: (projectId: string) =>
        ["hosts", projectId, "away"] as const,
    // The prefix of each of the project's hosts on its own.
    hostsOf: (projectId: string) =>
        ["host", projectId] as const,
    host: (projectId: string, hostId: string) =>
        ["host", projectId, hostId] as const,
    preparation: (projectId: string, hostId: string) =>
        ["preparation", projectId, hostId] as const,
    hostLogs: (projectID: string, hostID: string, channel: string) => ["host-logs", projectID, hostID, channel] as const,
    preparations: (projectId: string) =>
        ["preparations", projectId] as const,
    hostSysInfo: (projectId: string, hostId: string) =>
        ["hostSysInfo", projectId, hostId] as const,
    projectSessions: (projectId: string, query?: object) =>
        ["projectSessions", projectId, ...(query ? [query] : [])] as const,
    sessionStats: (projectId: string) =>
        ["projectSessions", projectId, "stats"] as const,
    hostMetrics: (projectId: string, hostId: string, range: string) =>
        ["hostMetrics", projectId, hostId, range] as const,
    hostSessionsOf: (projectId: string) =>
        ["hostSessions", projectId] as const,
    hostSessions: (projectId: string, hostId: string) =>
        ["hostSessions", projectId, hostId] as const,
    hostProcesses: (projectId: string, hostId: string) =>
        ["hostProcesses", projectId, hostId] as const,
    hostListeners: (projectId: string, hostId: string) =>
        ["hostListeners", projectId, hostId] as const,
    hostEnvironment: (projectId: string, hostId: string) =>
        ["hostEnvironment", projectId, hostId] as const,
    inventoryStatus: (projectId: string, hostId: string) =>
        ["inventoryStatus", projectId, hostId] as const,
    hostReportContents: (projectId: string, hostId: string) =>
        ["hostReportContents", projectId, hostId] as const,
    hostReports: (projectId: string, hostId: string) =>
        ["hostReports", projectId, hostId] as const,
    hostReport: (projectId: string, hostId: string, reportId: string, lang: string) =>
        ["hostReport", projectId, hostId, reportId, lang] as const,
    hostAnnotations: (projectId: string, hostId: string) =>
        ["hostAnnotations", projectId, hostId] as const,
    hostControlProof: (projectId: string, hostId: string) =>
        ["hostControlProof", projectId, hostId] as const,
    hostCommandHistory: (
        projectId: string,
        hostId: string,
        opts: object = {},
    ) => ["hostCommandHistory", projectId, hostId, opts] as const,
    hostSSHAudit: (projectId: string, hostId: string) =>
        ["hostSSHAudit", projectId, hostId] as const,
    hostAuthEvents: (projectId: string, hostId: string) =>
        ["hostAuthEvents", projectId, hostId] as const,
    hostAutostart: (projectId: string, hostId: string) =>
        ["hostAutostart", projectId, hostId] as const,
    hostContainers: (projectId: string, hostId: string) =>
        ["hostContainers", projectId, hostId] as const,
    // Not below hostContainers: collecting does not read a log again.
    containerLogs: (projectId: string, hostId: string, id: string, lines: number) =>
        ["containerLogs", projectId, hostId, id, lines] as const,
    hostCredentialFiles: (projectId: string, hostId: string) =>
        ["hostCredentialFiles", projectId, hostId] as const,
    hostNetworkSecurity: (projectId: string, hostId: string) =>
        ["hostNetworkSecurity", projectId, hostId] as const,
    hostPackageAudit: (projectId: string, hostId: string) =>
        ["hostPackageAudit", projectId, hostId] as const,
    hostServices: (projectId: string, hostId: string) =>
        ["hostServices", projectId, hostId] as const,
    // Without a host: those of all.
    hostBackups: (projectId: string, hostId?: string) =>
        hostId ? (["hostBackups", projectId, hostId] as const) : (["hostBackups", projectId] as const),
    backupChecks: (projectId: string) => ["backupChecks", projectId] as const,
    hostHardware: (projectId: string, hostId: string) =>
        ["hostHardware", projectId, hostId] as const,
    // Without a mount point: the file systems. With one: its last search.
    hostDiskSpace: (projectId: string, hostId: string, mountpoint?: string) =>
        ["hostDiskSpace", projectId, hostId, mountpoint ?? null] as const,
    hostDeveloperTools: (projectId: string, hostId: string) =>
        ["hostDeveloperTools", projectId, hostId] as const,
    hostTimeline: (projectId: string, hostId: string) =>
        ["hostTimeline", projectId, hostId] as const,
    hostNeighbours: (projectId: string, hostId: string) =>
        ["hostNeighbours", projectId, hostId] as const,
    terminals: () => ["terminals"] as const,
    networkMachines: (projectId: string, query?: object) =>
        query ? (["networkMachines", projectId, query] as const) : (["networkMachines", projectId] as const),
    vulnerabilities: (projectId: string, query?: object) =>
        query ? (["vulnerabilities", projectId, query] as const) : (["vulnerabilities", projectId] as const),
    hostWork: (projectId: string, hostId?: string) => ["hostWork", projectId, hostId ?? null] as const,
    problems: (projectId: string, query?: object) =>
        query ? (["problems", projectId, query] as const) : (["problems", projectId] as const),
    hostGitRepositories: (projectId: string, hostId: string) =>
        ["hostGitRepositories", projectId, hostId] as const,
    hostFileIntegrity: (projectId: string, hostId: string) =>
        ["hostFileIntegrity", projectId, hostId] as const,
    // Not under the host's: accepting must not ask for the lines again.
    fileDiff: (projectId: string, id: string, against: string) => ["fileDiff", projectId, id, against] as const,
    fileGroups: (projectId: string) => ["fileGroups", projectId] as const,
    stoppedInventory: (projectId: string, kinds: readonly string[]) => ["stoppedInventory", projectId, ...kinds] as const,
    fileWatch: (projectId: string) => ["fileWatch", projectId] as const,
    hostSecurityScan: (projectId: string, hostId: string, scanId?: string) =>
        ["hostSecurityScan", projectId, hostId, scanId ?? null] as const,
    hostSecurityScans: (projectId: string, hostId: string, limit: number) =>
        ["hostSecurityScans", projectId, hostId, limit] as const,
    hostSecurityChecks: (projectId: string, hostId: string) =>
        ["hostSecurityChecks", projectId, hostId] as const,
    hostConfigAudit: (projectId: string, hostId: string, auditId?: string) =>
        ["hostConfigAudit", projectId, hostId, auditId ?? null] as const,
    hostConfigAudits: (projectId: string, hostId: string, limit: number) =>
        ["hostConfigAudits", projectId, hostId, limit] as const,
    hostConfigAuditors: (projectId: string, hostId: string) =>
        ["hostConfigAuditors", projectId, hostId] as const,
    resumableJobs: (projectId: string, agentId: string, pluginId: string, method: string) =>
        ["resumableJobs", projectId, agentId, pluginId, method] as const,
    resumableJob: (projectId: string, jobId: string) =>
        ["resumableJob", projectId, jobId] as const,
    resumableSchedules: (projectId: string, agentId: string) =>
        ["resumableSchedules", projectId, agentId] as const,
    projectSecurityFindings: (projectId: string, opts: ListProjectFindingsOpts) =>
        ["projectSecurityFindings", projectId, opts] as const,
    findingsSummary: (projectId: string) =>
        ["projectSecurityFindings", projectId, "summary"] as const,
    pluginUpdates: (projectId: string) =>
        ["plugin-updates", projectId] as const,
    pendingHosts: (projectId: string) =>
        ["pendingHosts", projectId] as const,
    pendingHostsCount: (projectId: string) =>
        ["pendingHostsCount", projectId] as const,
    archivedHosts: (projectId: string) =>
        ["archivedHosts", projectId] as const,
    agentUpgradeSummary: (projectId: string) =>
        ["agentUpgradeSummary", projectId] as const,
    // The prefix of every list of tasks, and of all about one task.
    bulkTasks: (projectId: string) =>
        ["bulkTasks", projectId] as const,
    bulkTaskPages: (projectId: string, query: object) =>
        ["bulkTasks", projectId, query] as const,
    bulkTask: (projectId: string, taskId: string) =>
        ["bulkTask", projectId, taskId] as const,
    bulkTaskHosts: (projectId: string, taskId: string, query: object) =>
        ["bulkTask", projectId, taskId, "hosts", query] as const,
    // Not below the task: an answer does not change once it is there.
    bulkTaskHost: (projectId: string, taskId: string, seq: number, state: string) =>
        ["bulkTaskHost", projectId, taskId, seq, state] as const,
    cliPermissions: () => ["cliPermissions"] as const,
    sessions: () => ["sessions"] as const,
    accountPATs: (includeRevoked: boolean) =>
        ["accountPATs", includeRevoked] as const,
    accountPAT: (id: string) => ["accountPAT", id] as const,
    accessLevels: () => ["accessLevels"] as const,
    accessCheck: (target: object | undefined, text: string) => ["accessCheck", target, text] as const,
    roleDocument: (slug: string) => ["accessDocument", "role", slug] as const,
    tokenDocument: (id: string) => ["accessDocument", "token", id] as const,
    mcpInfo: () => ["mcpInfo"] as const,

    // The prefix of all about a project's alerts and alert rules.
    alerts: (projectId: string) =>
        ["alerts", projectId] as const,
    alertPages: (projectId: string, query: object) =>
        ["alerts", projectId, "pages", query] as const,
    // The open ones, for the tabs of the hosts.
    hostsWithAlerts: (projectId: string) =>
        ["alerts", projectId, "hosts"] as const,
    alertsSummary: (projectId: string) =>
        ["alerts", projectId, "summary"] as const,
    alertRules: (projectId: string) =>
        ["alerts", projectId, "rules"] as const,
    alertChannels: (projectId: string) =>
        ["alerts", projectId, "channels"] as const,
    alertMutes: (projectId: string, query: object) =>
        ["alerts", projectId, "mutes", query] as const,
    hostPreview: (projectId: string, message: string, host: string, online: boolean) =>
        ["host-preview", projectId, message, host, online] as const,
    channelDeliveries: (projectId: string, id: string) =>
        ["alerts", projectId, "channels", id, "deliveries"] as const,
    alert: (projectId: string, id: string) =>
        ["alerts", projectId, "alert", id] as const,

    // The prefix of all about a project's scripts. Their runs are bulk tasks.
    scripts: (projectId: string) =>
        ["scripts", projectId] as const,
    scriptList: (projectId: string) =>
        ["scripts", projectId, "list"] as const,
    readyScripts: (projectId: string) =>
        ["scripts", projectId, "ready"] as const,
    script: (projectId: string, id: string) =>
        ["scripts", projectId, "one", id] as const,
    scriptHosts: (projectId: string, of: object) =>
        ["scripts", projectId, "hosts", of] as const,
    newHostRuns: (projectId: string, hostId: string) =>
        ["scripts", projectId, "new-host", hostId] as const,
    // The prefix of all about a project's inspections and their runs.
    inspections: (projectId: string) =>
        ["inspections", projectId] as const,
    inspectionRuns: (projectId: string, id: string) =>
        ["inspections", projectId, "runs", id] as const,
    inspectionRun: (projectId: string, runId: string) =>
        ["inspections", projectId, "run", runId] as const,
    inspectionResults: (projectId: string, runId: string, query: object) =>
        ["inspections", projectId, "run", runId, "results", query] as const,

    // --- Project-scoped lists -------------------------------------
    serverActivities: (query: object) => ["server-activities", query] as const,
    serverActivity: (id: string) => ["server-activity", id] as const,
    activities: (projectId: string, query: object) =>
        ["activities", projectId, query] as const,
    desktopRecording: (projectId: string, id: string, withKeys: boolean) =>
        ["desktop-recording", projectId, id, withKeys] as const,
    recordings: (projectId: string, query?: object) =>
        ["recordings", projectId, ...(query ? [query] : [])] as const,
    inventorySearch: (projectId: string, kind: string, asked: object) =>
        ["inventorySearch", projectId, kind, asked] as const,
    inventoryCompare: (projectId: string, query?: object) =>
        ["inventoryCompare", projectId, ...(query ? [query] : [])] as const,
    transfers: (projectId: string, query: object) =>
        ["transfers", projectId, query] as const,
    recordingPolicy: (projectId: string, shellId: string) =>
        ["recordingPolicy", projectId, shellId] as const,
    access: (userId: string | undefined, projectId: string | undefined) => ["access", userId, projectId] as const,
    projectRoles: (userId: string | undefined, projectId: string) => ["projectRoles", userId, projectId] as const,
    members: (projectId: string) => ["members", projectId] as const,
    enrollment: (projectId: string) =>
        ["enrollment", projectId] as const,

    sshPolicy: (projectId: string) => ["sshPolicy", projectId] as const,
    desktopPolicy: (projectId: string) => ["desktopPolicy", projectId] as const,
    tunnels: (projectId: string) => ["tunnels", projectId] as const,
    tunnelPolicy: (projectId: string) => ["tunnelPolicy", projectId] as const,
    directPolicy: (projectId: string) => ["directPolicy", projectId] as const,
    joinPolicy: (projectId: string) => ["joinPolicy", projectId] as const,
    // Under joinKeys, so that revoking one refreshes all.
    joinKeysOfHost: (projectId: string, hostId: string) => ["joinKeys", projectId, "host", hostId] as const,
    joinKeysMadeBy: (projectId: string, userId: string) => ["joinKeys", projectId, "madeBy", userId] as const,
    joinKeysThatSearch: (projectId: string) => ["joinKeys", projectId, "search"] as const,
    joinKeys: (projectId: string, filter?: "active" | "all") => ["joinKeys", projectId, ...(filter ? [filter] : [])] as const,
    relayPolicy: (projectId: string) => ["relayPolicy", projectId] as const,

    // --- Server / project lookups --------------------------------
    projects: () => ["projects"] as const,
    project: (slug: string) => ["project", slug] as const,
    serverInfo: () => ["serverInfo"] as const,
    guides: (language: string) => ["guides", language] as const,
    apiReference: (version: string | undefined) => ["apiReference", version] as const,
    installPlatforms: () => ["installPlatforms"] as const,

    // --- Misc lookups --------------------------------------------
    ipInfo: (ip: string) => ["ipInfo", ip] as const,

    // --- Admin (server-wide) -------------------------------------
    adminUsers: () => ["adminUsers"] as const,
    accountLinks: () => ["accountLinks"] as const,
    displays: (projectID: string) => ["displays", projectID] as const,
    linkPurpose: (secret: string) => ["linkPurpose", secret] as const,
    globalRoles: (userId: string | undefined) => ["globalRoles", userId] as const,
    adminRoles: () => ["adminRoles"] as const,
    adminPermissions: () => ["adminPermissions"] as const,
    protections: () => ["protections"] as const,
    oldRecordings: (days: number) => ["oldRecordings", days] as const,
    secondFactorCoverage: () => ["secondFactorCoverage"] as const,
    adminSettings: () => ["adminSettings"] as const,
    serverBackup: () => ["serverBackup"] as const,
    serverBackupFile: () => ["serverBackupFile"] as const,
    serverChecks: () => ["serverChecks"] as const,
    serverStorage: () => ["serverStorage"] as const,
    newVersion: () => ["newVersion"] as const,
    usageStatistics: () => ["usageStatistics"] as const,
    topology: (projectId: string) => ["topology", projectId] as const,
    topologyHistories: (projectId: string) => ["topology", projectId, "history"] as const,
    /** of: a span up to now, or a time in the past. */
    topologyHistory: (projectId: string, of: string) => ["topology", projectId, "history", of] as const,
    topologyTraffic: (projectId: string) => ["topology-traffic", projectId] as const,

    // --- Account (current user) ----------------------------------
    secondFactor: () => ["secondFactor"] as const,
    passkeys: () => ["passkeys"] as const,
    accountTokens: () => ["accountTokens"] as const,
} as const;
