import { useQuery } from "@tanstack/react-query";

import StateView from "@/components/StateView";
import { type FileDiffLine, diffFileChange } from "@/lib/api";
import { cn } from "@/lib/cn";
import { qk } from "@/lib/queryKeys";
import { type TextKey, useT, word } from "@/i18n";


const LOOK: Record<FileDiffLine["op"], string> = {
    "+": "bg-success-soft text-success",
    "-": "bg-danger-soft text-danger",
    " ": "text-text-secondary",
    "@": "text-text-muted",
};
const SAID: Partial<Record<FileDiffLine["op"], TextKey>> = { "+": "collected:integrity.addedLine", "-": "collected:integrity.removedLine" };

// FileDiffView shows the lines a change changed. The server records each
// time it is asked, so it is asked once.
export default function FileDiffView(props: { projectID: string; hostID: string; id: string; against: "accepted" | "previous" }) {
    const t = useT();
    const { projectID, hostID, id, against } = props;
    const { data, error, refetch } = useQuery({
        queryKey: qk.fileDiff(projectID, id, against),
        queryFn: () => diffFileChange(projectID, hostID, id, against),
        staleTime: Infinity,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
    });
    if (!data) return <StateView state="loading" what={t("collected:integrity.lines")} error={error} onRetry={refetch} />;
    if (data.reason) return <p className="text-text-secondary">{word("collected:integrity.noLines", data.reason, t("collected:integrity.nothingToShow"))}</p>;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
            <div
                role="region"
                aria-label={t("collected:integrity.changedLines")}
                tabIndex={0}
                className="max-h-96 overflow-auto rounded-md border border-border font-mono text-xs"
            >
                <div className="w-max min-w-full py-1">
                    {data.lines.map((l, i) => (
                        <Line key={i} line={l} />
                    ))}
                </div>
            </div>
            {data.cut && <p className="text-xs text-text-secondary">{t("collected:integrity.cut")}</p>}
        </div>
    );
}

function Line({ line: l }: { line: FileDiffLine }) {
    const t = useT();
    const said = SAID[l.op];
    return (
        <div className={cn("flex whitespace-pre", LOOK[l.op])}>
            <span aria-hidden className="w-12 shrink-0 pr-3 text-right text-text-muted select-none">
                {l.new || l.old || ""}
            </span>
            <span aria-hidden className="w-4 shrink-0 select-none">
                {l.op === "@" ? "…" : l.op}
            </span>
            {said && <span className="sr-only">{t(said)}</span>}
            <span className="pr-3">{l.text}</span>
        </div>
    );
}
