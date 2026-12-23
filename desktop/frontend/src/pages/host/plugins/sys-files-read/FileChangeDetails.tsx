import DataList from "@/components/DataList";
import type { FileVersion } from "@/lib/api";

import { useMayOpen } from "../shared/FileLink";
import { text } from "../shared/details";
import FileDiffView from "./FileDiffView";
import { stateItems } from "./fileStates";
import { locale, useT } from "@/i18n";

const when = (unix: number) => new Date(unix * 1000).toLocaleString(locale());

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
    const t = useT();
    const mayRead = useMayOpen();
    const reviewed =
        v.reviewed_by && v.reviewed_at_unix
            ? t("collected:integrity.reviewedAt", { user: v.reviewed_by, time: when(v.reviewed_at_unix) })
            : v.reviewed_by;
    const kept = v.state.private ? "private" : v.state.owner_only ? "owner_only" : "";
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            {kept || !mayRead ? (
                <p className="text-text-secondary">{t(kept ? `collected:integrity.noLines.${kept}` : "collected:integrity.mayNotRead")}</p>
            ) : (
                <FileDiffView projectID={projectID} hostID={v.host_id} id={v.id} against={against} />
            )}
            <DataList
                items={[
                    {
                        label: t("collected:integrity.found"),
                        value: v.after_at_unix
                            ? t("collected:integrity.between", { from: when(v.after_at_unix), to: when(v.seen_at_unix) })
                            : when(v.seen_at_unix),
                    },
                    ...stateItems(v),
                    ...text(t("collected:facts.package"), v.package),
                    ...text(t("collected:integrity.reviewedBy"), reviewed),
                    ...text(t("collected:integrity.note"), v.note && <span className="whitespace-pre-wrap">{v.note}</span>),
                ]}
            />
        </div>
    );
}
