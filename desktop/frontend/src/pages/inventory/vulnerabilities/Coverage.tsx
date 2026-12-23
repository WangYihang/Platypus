import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import type { VulnerabilitiesPage as Page, VulnerabilitySource } from "@/lib/api";
import { fromNow } from "@/lib/time";

const GAPS = ["old_plugin", "not_loaded", "no_data", "never", "off"] as const;

/** Of which hosts nothing, or not everything, is known. */
export function Coverage({ page }: { page: Page }) {
    const t = useT();
    const gaps = GAPS.filter((s) => page.states[s]);
    if (gaps.length === 0) return null;
    return (
        <div className="text-sm text-text-secondary" data-testid="vulnerabilities-coverage">
            {gaps.map((s) => (
                <p key={s}>{t(`vulnerabilities:coverage.${s}`, { count: page.states[s] ?? 0 })}</p>
            ))}
        </div>
    );
}

/** Where what is known comes from, and how old it is. */
export function Sources({ sources }: { sources: readonly VulnerabilitySource[] }) {
    const t = useT();
    const failed = sources.filter((s) => s.failed);
    const line = sources.map(({ name, read_unix }) =>
        read_unix ? t("vulnerabilities:source.read", { name, when: fromNow(new Date(read_unix * 1000)) }) : t("vulnerabilities:source.never", { name }),
    );
    return (
        <div className="grid gap-2 text-xs text-text-secondary" data-testid="vulnerabilities-sources">
            {failed.map((s) => (
                <Alert key={s.id} tone="warning" title={t("vulnerabilities:source.failed", { name: s.name })}>
                    {s.error}
                </Alert>
            ))}
            <p>{line.length > 0 ? t("vulnerabilities:source.all", { sources: line.join(" · ") }) : t("vulnerabilities:source.none")}</p>
        </div>
    );
}
