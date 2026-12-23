// The keys of the texts, as types: a key that is not in the English files
// does not compile. One line per namespace.

interface Texts {
    activities: typeof import("./locales/en-US/activities.json");
    backups: typeof import("./locales/en-US/backups.json");
    common: typeof import("./locales/en-US/common.json");
    diskSpace: typeof import("./locales/en-US/diskSpace.json");
    files: typeof import("./locales/en-US/files.json");
    hardware: typeof import("./locales/en-US/hardware.json");
    layout: typeof import("./locales/en-US/layout.json");
    login: typeof import("./locales/en-US/login.json");
    logs: typeof import("./locales/en-US/logs.json");
    notifications: typeof import("./locales/en-US/notifications.json");
    onboarding: typeof import("./locales/en-US/onboarding.json");
    preferences: typeof import("./locales/en-US/preferences.json");
    problems: typeof import("./locales/en-US/problems.json");
    security: typeof import("./locales/en-US/security.json");
    services: typeof import("./locales/en-US/services.json");
}

type Names<T> = keyof T & string;
// "hosts_one" and "hosts_other" are the forms of the key "hosts".
type Singular<K extends string> = K extends `${infer Key}_${"one" | "other"}` ? Key : K;
type Keys<T> = { [K in Names<T>]: T[K] extends string ? Singular<K> : `${K}.${Keys<T[K]>}` }[Names<T>];
type Groups<T> = { [K in Names<T>]: T[K] extends string ? never : K | `${K}.${Groups<T[K]>}` }[Names<T>];

export type Namespace = keyof Texts;
/** "hosts:list.title" */
export type TextKey = { [N in Namespace]: `${N}:${Keys<Texts[N]>}` }[Namespace];
/** The part of a key before its last dot: "security:severity". */
export type TextGroup = { [N in Namespace]: `${N}:${Groups<Texts[N]>}` }[Namespace];
