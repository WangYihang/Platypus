import { useQuery } from "@tanstack/react-query";

import StateView from "@/components/StateView";
import { type FileDiffLine, diffFileChange } from "@/lib/api";
import { cn } from "@/lib/cn";
import { qk } from "@/lib/queryKeys";

import { NO_LINES } from "./fileStates";

const LOOK: Record<FileDiffLine["op"], string> = {
    "+": "bg-success-soft text-success",
    "-": "bg-danger-soft text-danger",
    " ": "text-text-secondary",
    "@": "text-text-muted",
};
const SAID: Partial<Record<FileDiffLine["op"], string>> = { "+": "Added: ", "-": "Removed: " };

// FileDiffView shows the lines a change changed. The server records each
// time it is asked, so it is asked once.
export default function FileDiffView(props: { projectID: string; hostID: string; id: string; against: "accepted" | "previous" }) {
    const { projectID, hostID, id, against } = props;
    const { data, error, refetch } = useQuery({
        queryKey: qk.fileDiff(projectID, id, against),
        queryFn: () => diffFileChange(projectID, hostID, id, against),
        staleTime: Infinity,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
    });
    if (!data) return <StateView state="loading" what="the lines" error={error} onRetry={refetch} />;
    if (data.reason) return <p className="text-text-secondary">{NO_LINES[data.reason] ?? "There are no lines to show."}</p>;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
            <div
                role="region"
                aria-label="Changed lines"
                tabIndex={0}
                className="max-h-96 overflow-auto rounded-md border border-border font-mono text-xs"
            >
                <div className="w-max min-w-full py-1">
                    {data.lines.map((l, i) => (
                        <div key={i} className={cn("flex whitespace-pre", LOOK[l.op])}>
                            <span aria-hidden className="w-12 shrink-0 pr-3 text-right text-text-muted select-none">
                                {l.new || l.old || ""}
                            </span>
                            <span aria-hidden className="w-4 shrink-0 select-none">
                                {l.op === "@" ? "…" : l.op}
                            </span>
                            {SAID[l.op] && <span className="sr-only">{SAID[l.op]}</span>}
                            <span className="pr-3">{l.text}</span>
                        </div>
                    ))}
                </div>
            </div>
            {data.cut && <p className="text-xs text-text-secondary">Only the first part is shown.</p>}
        </div>
    );
}
