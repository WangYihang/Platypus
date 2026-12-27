import DataList from "@/components/DataList";
import type { BulkTaskHost } from "@/lib/api";
import { t } from "@/i18n";

/** Where a task moved the files of a host to, and those that stayed. */
export function RemovedPaths({ removed: { failures = [], trash } }: { removed: NonNullable<BulkTaskHost["removed"]> }) {
    const mono = (s: string) => <span className="font-mono text-xs break-all">{s}</span>;
    return (
        <>
            {trash && <DataList items={[{ label: t("tasks:removed.trash"), value: mono(trash) }]} />}
            {failures.length > 0 && (
                <section aria-label={t("tasks:removed.stayed")}>
                    <h3 className="mb-1 text-sm text-text-secondary">{t("tasks:removed.stayed")}</h3>
                    <ul className="grid gap-3 text-sm">
                        {failures.map((f) => (
                            <li key={f.path} className="grid gap-0.5">
                                {mono(f.path)}
                                <span className="font-mono text-xs break-all text-text-secondary">{f.error}</span>
                            </li>
                        ))}
                    </ul>
                </section>
            )}
        </>
    );
}
