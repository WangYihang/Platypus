import type { UsageStatistics } from "@/lib/api/usageStatistics";

const message = { format: 1, version: "2.15.0", system: "linux/amd64", database: "sqlite", hosts: "11-50", host_systems: ["linux", "windows"], age: "1-6 months", features: [] };

/** A server of a release that nobody has answered for. */
export const unanswered: UsageStatistics = {
    available: true,
    receiver: "usage.example.com",
    ask: true,
    sharing: false,
    message,
    fields: [{ name: "database", why: { en: "Which database gets the work", zh: "优先改进哪种数据库" } }],
};

export const off: UsageStatistics = { ...unanswered, ask: false };
export const on: UsageStatistics = { ...off, sharing: true, next: "2027-01-12T10:00:00Z" };
export const sent: UsageStatistics = { ...on, last: { at: "2027-01-05T03:12:00Z", arrived: true, message: { ...message, version: "2.14.9" } } };
