import { Alert } from "@/components/ui/alert";
import type { AlertKind, AlertRulePreview as Preview } from "@/lib/api";
import { plural } from "@/pages/fleet/agentUpgrades";

// summary says what a preview counted, which depends on the kind of rule,
// and what that means for the alerts to come.
function summary(kind: AlertKind, p: Preview): { title: string; note?: string } {
    const on = p.found > 0 ? ` on ${plural(p.hosts, "host")}` : "";
    switch (kind) {
        case "host_offline":
            return {
                title: `${plural(p.found, "host")} offline that long now`,
                note: "Hosts that went offline before the rule was turned on open no alert.",
            };
        case "usage_high":
            return {
                title: `${plural(p.found, "alert")} now${on}`,
                note: "After the rule is turned on it takes as many minutes as it says before the first one opens.",
            };
        case "finding_new":
            return {
                title: `${plural(p.found, "finding")} of that severity now${on}`,
                note: "These are the baseline and open no alerts, only later ones do.",
            };
        case "host_health":
        case "service_failed":
        case "backup_problem":
            return {
                title: `${plural(p.found, "problem")} of that severity now${on}`,
                note: "These open no alerts, only later ones do. More than 10 in one collection open one alert.",
            };
        case "item_new":
            return {
                title: `${p.found} new in the last 7 days${on}`,
                note: "More than 10 of a kind in one collection open one alert.",
            };
        case "file_changed":
            return {
                title: `${plural(p.found, "open change")} of that severity now${on}`,
                note: "These open no alerts, only later ones do. More than 10 in one scan open one alert.",
            };
        case "ssh_key_added":
            return {
                title: `${plural(p.found, "SSH key")} known now${on}`,
                note: "These are the baseline and open no alerts, only later ones do. Earlier audits are not stored, so the past cannot be replayed.",
            };
        default:
            return { title: `${plural(p.found, "alert")} in the last 7 days${on}`, note: "What repeats while its alert is open is counted there and opens no other." };
    }
}

// AlertRulePreview is what a rule finds in the stored data.
export default function AlertRulePreview({ kind, preview: p }: { kind: AlertKind; preview: Preview }) {
    const { title, note } = summary(kind, p);
    const hidden = p.found - p.examples.length;
    return (
        <Alert title={title} data-testid="alert-rule-preview">
            <p>
                The rule covers {plural(p.hosts_in_scope, "host")}. {note}
            </p>
            {p.truncated && (
                <p className="text-warning">
                    There are too many login records to read them all: only {p.hosts_checked} of {p.hosts_in_scope} hosts were checked in
                    full, so the real number may be higher.
                </p>
            )}
            {p.examples.length > 0 && (
                <ul className="mt-2 max-h-48 divide-y divide-border overflow-y-auto">
                    {p.examples.map((e, i) => (
                        <li key={i} className="py-1.5">
                            <span className="font-medium text-text-primary">{e.hostname}</span> {e.title}
                            {e.detail && <span className="block text-xs">{e.detail}</span>}
                        </li>
                    ))}
                    {hidden > 0 && <li className="py-1.5">and {hidden} more</li>}
                </ul>
            )}
        </Alert>
    );
}
