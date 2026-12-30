import type { BulkTask, BulkTaskHost, BulkTaskKind } from "@/lib/api";
import { SEVERITIES } from "@/lib/severity";
import type { InventoryKind } from "@/lib/inventoryKinds";
import type { HostViewKey } from "@/pages/host/views";
import { t, word } from "@/i18n";

// What is done on the page of a host and goes on as a task: scans, readings
// and actions. The task says how it ends; the page of the host has the result.

const PLACES = {
    security_scan: "security",
    config_audit: "config",
    service_action: "services",
    container_action: "containers",
} as const satisfies Partial<Record<BulkTaskKind, HostViewKey>>;

const READ_VIEWS: Record<InventoryKind | "package_files", HostViewKey> = {
    environment: "environment",
    command_history: "history",
    ssh_audit: "ssh",
    auth_events: "logins",
    autostart: "autostart",
    containers: "containers",
    credential_files: "credential-files",
    network_security: "network-security",
    package_audit: "package-audit",
    package_files: "package-audit",
    hardware: "hardware",
    developer_tools: "developer-tools",
    git_repositories: "repositories",
    file_integrity: "file-integrity",
    neighbours: "neighbours",
    services: "services",
    backups: "backups",
    vulnerabilities: "vulnerabilities",
};

const readView = (read: string) => (READ_VIEWS as Record<string, HostViewKey | undefined>)[read];

type OnePlaceKind = keyof typeof PLACES | "inventory_read";

export const isOnePlace = (kind: BulkTaskKind): kind is OnePlaceKind => kind === "inventory_read" || kind in PLACES;

const isAction = (kind: BulkTaskKind) => kind === "service_action" || kind === "container_action";

/** Whether it waits for a free place on the server. Of these, only a reading does. */
export const waitsForPlace = ({ kind, state, counts }: Pick<BulkTask, "kind" | "state" | "counts">) =>
    kind === "inventory_read" && state === "running" && !!counts.queued;

/** The view of the host that has the result, for the tasks that have one. */
export function placeOf({ kind, title }: Pick<BulkTask, "kind" | "title">): HostViewKey | undefined {
    if (kind === "inventory_read") return readView(title);
    return (PLACES as Partial<Record<BulkTaskKind, HostViewKey>>)[kind];
}

export function onePlaceTitle(kind: OnePlaceKind, title: string): string {
    if (kind === "inventory_read") {
        if (title === "package_files") return t("tasks:title.package_files");
        const view = readView(title);
        return t("tasks:title.inventory_read", { what: view ? t(`layout:views.${view}`) : title });
    }
    if (!isAction(kind)) return t(`tasks:kind.${kind}`);
    const [action = "", ...target] = title.split(" ");
    return `${word("tasks:action", action, action)} ${target.join(" ")}`;
}

export const onePlaceUnknown = (kind: OnePlaceKind) => t(isAction(kind) ? "tasks:onHost.actionUnknown" : "tasks:onHost.readUnknown");

/** What became of it, in a sentence; "" when its state says it all. */
export function onePlaceSentence(kind: BulkTaskKind, { state, code, job, error }: BulkTaskHost): string {
    if (state === "queued") return kind === "inventory_read" ? t("tasks:onHost.noPlace") : "";
    if (code === "server_busy") return t("tasks:code.server_busy");
    if (state === "succeeded") return isAction(kind) ? "" : [foundSentence(job?.found), t("tasks:onHost.stored")].filter(Boolean).join(t("common:space"));
    // Of a scan it may begin with a code.
    if (state !== "running") return word("tasks:code", error?.split(":", 1)[0] ?? "", error ?? "");
    if (job?.waiting) return t("tasks:onHost.waiting");
    return job?.total ? t("tasks:onHost.progress", { percent: Math.round((job.done / job.total) * 100) }) : "";
}

/** What a scan found, by severity. */
function foundSentence(found: NonNullable<BulkTaskHost["job"]>["found"]): string {
    if (!found) return "";
    const counts = SEVERITIES.flatMap((s) => (found[s] ? t(`common:bySeverity.${s}`, { n: found[s] }) : []));
    return counts.length > 0 ? t("tasks:onHost.found", { counts: counts.join(t("common:listComma")) }) : t("tasks:onHost.foundNone");
}
