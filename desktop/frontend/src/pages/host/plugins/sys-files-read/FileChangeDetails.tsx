import DataList from "@/components/DataList";
import type { FileVersion } from "@/lib/api";

import { useMayOpen } from "../shared/FileLink";
import { text } from "../shared/details";
import FileDiffView from "./FileDiffView";
import { NO_LINES, stateItems } from "./fileStates";

const when = (unix: number) => new Date(unix * 1000).toLocaleString();

// FileChangeDetails is one version of a watched file: its facts, who
// reviewed it, and the lines that changed for who may read files.
export default function FileChangeDetails({
    projectID,
    version: v,
    against,
}: {
    projectID: string;
    version: FileVersion;
    /** What the lines are compared with. */
    against: "accepted" | "previous";
}) {
    const mayRead = useMayOpen();
    const reviewed = v.reviewed_by && `${v.reviewed_by}${v.reviewed_at_unix ? `, ${when(v.reviewed_at_unix)}` : ""}`;
    const kept = v.state.private ? "private" : v.state.owner_only ? "owner_only" : "";
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            {kept || !mayRead ? (
                <p className="text-text-secondary">{NO_LINES[kept] ?? "To see the lines you need permission to read files."}</p>
            ) : (
                <FileDiffView projectID={projectID} hostID={v.host_id} id={v.id} against={against} />
            )}
            <DataList
                items={[
                    { label: "Found", value: v.after_at_unix ? `Between ${when(v.after_at_unix)} and ${when(v.seen_at_unix)}` : when(v.seen_at_unix) },
                    ...stateItems(v),
                    ...text("Package", v.package),
                    ...text("Reviewed by", reviewed),
                    ...text("Note", v.note && <span className="whitespace-pre-wrap">{v.note}</span>),
                ]}
            />
        </div>
    );
}
