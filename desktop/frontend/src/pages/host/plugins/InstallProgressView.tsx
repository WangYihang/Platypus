// Shared views of a plugin install's outcome: the spinner while the
// agent installs, and the result with the phases the agent reported.
// Used by the marketplace and the install-from-files dialogs.

import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { font, palette, space } from "@/layout/theme";
import type { InstallProgress, InstallResult } from "@/lib/api/agents/plugins";
import Mono from "@/components/Mono";
import { Spinner } from "@/components/ui/spinner";
import { Alert } from "@/components/ui/alert";
import { useT, word } from "@/i18n";

// InstallingView is what a dialog shows while hosts work.
export function InstallingView({ children }: { children: ReactNode }) {
    return (
        <div role="status" className="flex flex-col items-center gap-2 p-5 text-sm text-text-muted">
            <Spinner className="size-6" />
            {children}
        </div>
    );
}

export function InstallResultView({
    result,
    onClose,
    onReset,
    hint,
}: {
    result: InstallResult;
    onClose: () => void;
    onReset: () => void;
    /** Plain-language explanation of a failure, shown above the
     *  phase list. */
    hint?: string | null;
}) {
    const t = useT();
    const ok = result.status === "installed";
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <Alert tone={ok ? "success" : "danger"} title={ok ? t("plugins:install.installed") : t("plugins:install.failed")}>
                <Mono>
                    {result.plugin_id} v{result.version}
                </Mono>
                {hint && <p>{hint}</p>}
            </Alert>
            <ol
                style={{
                    margin: 0,
                    padding: 0,
                    listStyle: "none",
                    display: "flex",
                    flexDirection: "column",
                    gap: 2,
                }}
            >
                {result.progress.map((p, i) => (
                    <li
                        key={i}
                        style={{
                            fontSize: font.size.xs,
                            fontFamily: font.mono,
                            color: phaseColor(p),
                        }}
                    >
                        <PhaseLine progress={p} />
                    </li>
                ))}
            </ol>
            <div style={{ display: "flex", justifyContent: "flex-end", gap: space[2] }}>
                {!ok && (
                    <Button variant="outline" onClick={onReset}>
                        {t("plugins:install.another")}
                    </Button>
                )}
                <Button onClick={onClose}>{t("common:actions.close")}</Button>
            </div>
        </div>
    );
}

function PhaseLine({ progress }: { progress: InstallProgress }) {
    const t = useT();
    const phaseLabel = word("plugins:install.phase", progress.phase.replace(/^PHASE_/, ""));
    if (progress.error_message) {
        return (
            <span>
                {phaseLabel}: {progress.error_code}: {progress.error_message}
            </span>
        );
    }
    if (progress.bytes_total) {
        return (
            <span>
                {t("plugins:install.bytes", { phase: phaseLabel, done: progress.bytes_done ?? 0, total: progress.bytes_total })}
            </span>
        );
    }
    return <span>{phaseLabel}</span>;
}

function phaseColor(p: InstallProgress): string {
    if (p.phase.endsWith("FAILED")) return palette.danger;
    if (p.phase.endsWith("INSTALLED")) return palette.success ?? palette.textPrimary;
    return palette.textMuted;
}
