import { Link } from "react-router-dom";

import RelativeTime from "@/components/RelativeTime";
import Section from "@/components/Section";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useT, word } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref, projectHref } from "@/layout/nav";
import type { Host } from "@/lib/api";
import type { Access } from "@/lib/permissions";
import { useUrgentProblems } from "@/lib/queries/problems";
import { severityTone, worstSeverity } from "@/lib/severity";
import { PROBLEM_VIEWS, problemDetail, problemText } from "@/pages/inventory/problemText";

const SHOWN = 3;

// HostProblems is what is broken on the host, the worst first, at the top of
// its page. Nothing when no problem is known.
export default function HostProblems({ host, access }: { host: Host; access: Access }) {
    const t = useT();
    const { slug } = useCurrentProject();
    const { data } = useUrgentProblems(host.project_id, access.can("inventory:read"), host.id);
    if (!data || !worstSeverity({ ...data.counts })) return null;
    const all = data.counts.critical + data.counts.high + data.counts.medium;
    return (
        <Section
            title={t("problems:host.title")}
            aside={
                <Link to={projectHref(slug, `inventory/problems?host_id=${host.id}`)} className="hover:underline">
                    {t("problems:host.all", { count: all })}
                </Link>
            }
        >
            <ul className="divide-y rounded-lg border" data-testid="host-problems">
                {data.items.slice(0, SHOWN).map((p) => (
                    <li key={[p.kind, p.item, p.problem].join("\n")} className="flex items-start gap-3 px-4 py-2.5">
                        <Badge tone={severityTone(p.severity)}>{word("security:severity", p.severity)}</Badge>
                        <div className="min-w-0 grow wrap-anywhere">
                            <Button asChild variant="link" className="h-auto p-0 whitespace-normal">
                                <Link to={hostHref(slug, host.id, PROBLEM_VIEWS[p.kind])}>{problemText(p).title}</Link>
                            </Button>
                            <p className="text-sm text-text-secondary">{problemDetail(p)}</p>
                        </div>
                        <span className="shrink-0 text-sm text-text-secondary">
                            <RelativeTime value={new Date(p.first_seen_unix * 1000)} />
                        </span>
                    </li>
                ))}
            </ul>
        </Section>
    );
}
