// Shared views of a plugin install's outcome: the spinner while the
// agent installs, and the result with the phases the agent reported.
// Used by the marketplace and the install-from-files dialogs.

import { CheckCircle2, Loader2, XCircle } from "lucide-react";

import { Button } from "@/components/ui/button";
import { palette, space } from "@/layout/theme";
import type { InstallProgress, InstallResult } from "@/lib/api/agents/plugins";

export function InstallingView() {
    return (
        <div
            style={{
                display: "flex",
                flexDirection: "column",
                alignItems: "center",
                gap: space[2],
                padding: space[5],
            }}
        >
            <Loader2 className="size-6 animate-spin" />
            <span style={{ fontSize: 13, color: palette.textMuted }}>
                Installing — verifying signature, extracting, loading…
            </span>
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
    const ok = result.status === "installed";
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    gap: space[2],
                    padding: space[3],
                    border: `1px solid ${palette.border}`,
                    borderRadius: 8,
                    background: palette.surface,
                }}
            >
                {ok ? (
                    <CheckCircle2 className="size-5 text-green-600" />
                ) : (
                    <XCircle className="size-5 text-red-600" />
                )}
                <div style={{ display: "flex", flexDirection: "column" }}>
                    <span style={{ fontSize: 13, fontWeight: 600 }}>
                        {ok ? "Installed" : "Install failed"}
                    </span>
                    <span style={{ fontSize: 11, color: palette.textMuted }}>
                        {result.plugin_id} v{result.version}
                    </span>
                </div>
            </div>
            {hint && (
                <div role="alert" style={{ fontSize: 12, color: palette.danger }}>
                    {hint}
                </div>
            )}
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
                            fontSize: 11,
                            fontFamily: "monospace",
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
                        Try another
                    </Button>
                )}
                <Button onClick={onClose}>Close</Button>
            </div>
        </div>
    );
}

function PhaseLine({ progress }: { progress: InstallProgress }) {
    const phaseLabel = progress.phase.replace(/^PHASE_/, "");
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
                {phaseLabel} — {progress.bytes_done ?? 0} / {progress.bytes_total} bytes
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
