import type { SSHKeyChanges, SSHKeyFile } from "@/lib/api";
import { useT } from "@/i18n";

const TONE: Partial<Record<SSHKeyFile["state"], string>> = { failed: "text-danger", left: "text-danger", waiting: "text-warning" };

// SSHKeyFiles is what an SSH key task did to each file of a host.
export default function SSHKeyFiles({ changes }: { changes: SSHKeyChanges }) {
    const t = useT();
    const { files = [], unseen = [], unchecked } = changes;
    return (
        <>
            {files.length > 0 && (
                <section aria-label={t("tasks:keys.files")}>
                    <h3 className="mb-1 text-sm text-text-secondary">{t("tasks:keys.files")}</h3>
                    <ul className="grid gap-3 text-sm">
                        {files.map((f) => (
                            <li key={`${f.user} ${f.path} ${f.state}`} className="grid gap-0.5">
                                <span>
                                    <span className="font-mono">{f.user}</span>{" "}
                                    <span className={TONE[f.state] ?? "text-text-secondary"}>
                                        {t(`tasks:keys.state.${f.state}`, { count: f.keys ?? 0 })}
                                    </span>
                                </span>
                                <span className="font-mono text-xs break-all">{f.path}</span>
                                {f.copy && (
                                    <span className="text-xs break-all text-text-secondary">{t("tasks:keys.copy", { path: f.copy })}</span>
                                )}
                                {f.error && <span className="font-mono text-xs break-all text-text-secondary">{f.error}</span>}
                            </li>
                        ))}
                    </ul>
                </section>
            )}
            {unseen.length > 0 && (
                <p className="text-sm text-text-secondary">{t("tasks:keys.unseen", { names: unseen.join(", ") })}</p>
            )}
            {unchecked && <p className="text-sm text-text-secondary">{t("tasks:keys.unchecked")}</p>}
        </>
    );
}
