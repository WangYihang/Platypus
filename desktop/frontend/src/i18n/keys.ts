// The keys of the texts, as types: a key that is not in the English files
// does not compile. One line per namespace.

/** An edition adds its namespaces to it. */
export interface Texts {
    access: typeof import("./locales/en-US/access.json");
    account: typeof import("./locales/en-US/account.json");
    activities: typeof import("./locales/en-US/activities.json");
    admin: typeof import("./locales/en-US/admin.json");
    alerts: typeof import("./locales/en-US/alerts.json");
    backups: typeof import("./locales/en-US/backups.json");
    bigScreen: typeof import("./locales/en-US/bigScreen.json");
    collected: typeof import("./locales/en-US/collected.json");
    common: typeof import("./locales/en-US/common.json");
    desktop: typeof import("./locales/en-US/desktop.json");
    diskSpace: typeof import("./locales/en-US/diskSpace.json");
    drop: typeof import("./locales/en-US/drop.json");
    enrollment: typeof import("./locales/en-US/enrollment.json");
    files: typeof import("./locales/en-US/files.json");
    hardware: typeof import("./locales/en-US/hardware.json");
    help: typeof import("./locales/en-US/help.json");
    host: typeof import("./locales/en-US/host.json");
    hostLog: typeof import("./locales/en-US/hostLog.json");
    hosts: typeof import("./locales/en-US/hosts.json");
    inspections: typeof import("./locales/en-US/inspections.json");
    inventory: typeof import("./locales/en-US/inventory.json");
    layout: typeof import("./locales/en-US/layout.json");
    login: typeof import("./locales/en-US/login.json");
    logSearch: typeof import("./locales/en-US/logSearch.json");
    logs: typeof import("./locales/en-US/logs.json");
    lookOnly: typeof import("./locales/en-US/lookOnly.json");
    notifications: typeof import("./locales/en-US/notifications.json");
    onboarding: typeof import("./locales/en-US/onboarding.json");
    overview: typeof import("./locales/en-US/overview.json");
    pluginReport: typeof import("./locales/en-US/pluginReport.json");
    plugins: typeof import("./locales/en-US/plugins.json");
    preferences: typeof import("./locales/en-US/preferences.json");
    prepare: typeof import("./locales/en-US/prepare.json");
    problems: typeof import("./locales/en-US/problems.json");
    recordings: typeof import("./locales/en-US/recordings.json");
    scripts: typeof import("./locales/en-US/scripts.json");
    security: typeof import("./locales/en-US/security.json");
    services: typeof import("./locales/en-US/services.json");
    settings: typeof import("./locales/en-US/settings.json");
    share: typeof import("./locales/en-US/share.json");
    shortcuts: typeof import("./locales/en-US/shortcuts.json");
    sshTools: typeof import("./locales/en-US/sshTools.json");
    statistics: typeof import("./locales/en-US/statistics.json");
    system: typeof import("./locales/en-US/system.json");
    tasks: typeof import("./locales/en-US/tasks.json");
    terminal: typeof import("./locales/en-US/terminal.json");
    topology: typeof import("./locales/en-US/topology.json");
    transfers: typeof import("./locales/en-US/transfers.json");
    tunnels: typeof import("./locales/en-US/tunnels.json");
    vulnerabilities: typeof import("./locales/en-US/vulnerabilities.json");
    work: typeof import("./locales/en-US/work.json");
}

type Names<T> = keyof T & string;
// "hosts_one" and "hosts_other" are the forms of the key "hosts".
type Singular<K extends string> = K extends `${infer Key}_${"one" | "other"}` ? Key : K;
type Keys<T> = { [K in Names<T>]: T[K] extends string ? Singular<K> : `${K}.${Keys<T[K]>}` }[Names<T>];
type Groups<T> = { [K in Names<T>]: T[K] extends string ? never : K | `${K}.${Groups<T[K]>}` }[Names<T>];

/** English has no findings: it shows what the server and plugins sent. */
export type Namespace = keyof Texts | "findings";
/** "hosts:list.title" */
export type TextKey = { [N in keyof Texts]: `${N}:${Keys<Texts[N]>}` }[keyof Texts];
/** The part of a key before its last dot: "security:severity". */
export type TextGroup = { [N in keyof Texts]: `${N}:${Groups<Texts[N]>}` }[keyof Texts];
