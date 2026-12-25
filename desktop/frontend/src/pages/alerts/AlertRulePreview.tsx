import { Alert } from "@/components/ui/alert";
import type { AlertKind, AlertRulePreview as Preview } from "@/lib/api";
import { counted } from "@/lib/nouns";
import { sentences } from "@/lib/sentence";
import { kindOf } from "./kinds";
import { t, useT } from "@/i18n";

const COUNTS = {
    host_offline: "offline",
    host_indirect: "indirect",
    usage_high: "usage",
    disk_filling: "filling",
    finding_new: "findings",
    host_health: "problems",
    service_failed: "problems",
    backup_problem: "problems",
    vulnerability_new: "vulnerabilities",
    item_new: "items",
    file_changed: "files",
    ssh_key_added: "keys",
    login_after_failures: "past",
    login_failures: "past",
    oom_kill: "past",
    machine_changed: "past",
    script_failed: "scripts",
} as const satisfies Record<AlertKind, string>;

// summary says what a preview counted, which depends on the kind of rule,
// and what that means for the alerts to come.
function summary(kind: AlertKind, p: Preview): { title: string; note: string } {
    const what = COUNTS[kind] ?? "past";
    const where = p.hosts > 0 ? t("alerts:preview.onHosts", { hosts: counted(t, "host", p.hosts, p.hosts) }) : "";
    return { title: t(`alerts:preview.found.${what}`, { count: p.found, where }), note: t(`alerts:preview.note.${what}`) };
}

// AlertRulePreview is what a rule finds in the stored data.
export default function AlertRulePreview({ kind, preview: p }: { kind: AlertKind; preview: Preview }) {
    const t = useT();
    const { title, note } = summary(kind, p);
    const hidden = p.found - p.examples.length;
    return (
        <Alert title={title} data-testid="alert-rule-preview">
            <p>
                {!kindOf(kind)?.noHost && t("alerts:preview.covers", { count: p.hosts_in_scope }) + t("common:space")}
                {note}
            </p>
            {p.truncated && (
                <p className="text-warning">
                    {t("alerts:preview.truncated", { checked: p.hosts_checked, all: p.hosts_in_scope })}
                </p>
            )}
            {p.examples.length > 0 && (
                <ul className="mt-2 max-h-48 divide-y divide-border overflow-y-auto">
                    {p.examples.map((e, i) => (
                        <li key={i} className="py-1.5">
                            <span className="font-medium text-text-primary">{e.hostname}</span> {sentences(e.title, e.texts?.title)}
                            {e.detail && <span className="block text-xs">{sentences(e.detail, e.texts?.detail)}</span>}
                        </li>
                    ))}
                    {hidden > 0 && <li className="py-1.5">{t("alerts:preview.more", { n: hidden })}</li>}
                </ul>
            )}
        </Alert>
    );
}
