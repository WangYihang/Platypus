import { useMemo, useState } from "react";
import dayjs from "dayjs";

import HostLink from "@/components/HostLink";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { locale, useT } from "@/i18n";

import { type Row, split } from "./found";

/** How many are drawn at first, and more with each click. */
const PAGE = 300;

const COLUMNS = "md:grid md:grid-cols-[6.5rem_9rem_10rem_minmax(0,1fr)] md:gap-4";

// LogEntries is what was found, by day.
export default function LogEntries({ rows, wanted, project }: { rows: readonly Row[]; wanted: string; project: string }) {
    const t = useT();
    const [shown, setShown] = useState(PAGE);
    const days = useMemo(
        () => [...Map.groupBy(rows.slice(0, shown), (r) => (r.time ? dayjs(r.time).format("YYYY-MM-DD") : ""))],
        [rows, shown],
    );
    return (
        <>
            <div className="overflow-hidden rounded-lg border border-border text-xs">
                <div className={`hidden border-b border-border px-4 py-2 font-medium text-text-secondary ${COLUMNS}`}>
                    <span>{t("logSearch:entries.time")}</span>
                    <span>{t("logSearch:entries.host")}</span>
                    <span>{t("logSearch:entries.source")}</span>
                    <span>{t("logSearch:entries.text")}</span>
                </div>
                {days.map(([day, entries]) => (
                    <section key={day} className="border-border not-first:border-t md:nth-2:border-t-0">
                        <h3 className="px-4 py-1.5 text-text-muted">{day ? dayjs(day).toDate().toLocaleDateString(locale()) : t("logSearch:entries.noTime")}</h3>
                        {entries.map((r, i) => (
                            <article key={i} className={`grid grid-cols-[auto_auto_1fr] gap-x-3 gap-y-1 border-t border-border px-4 py-2 ${COLUMNS}`}>
                                <time dateTime={r.time} className="font-mono text-text-secondary">{r.time ? dayjs(r.time).format("HH:mm:ss.SSS") : "—"}</time>
                                <span className="truncate"><HostLink project={project} id={r.host.host_id} name={r.host.hostname} /></span>
                                <span className="truncate font-mono text-text-secondary" title={r.source}>{r.source}</span>
                                <span className="col-span-3 font-mono whitespace-pre-wrap wrap-anywhere text-text-primary md:col-span-1">
                                    {split(r.text, wanted).map((piece, j) =>
                                        j % 2 ? <mark key={j} className="rounded-xs bg-warning-soft text-text-primary">{piece}</mark> : piece,
                                    )}
                                    {r.cut && <Badge className="ml-2 font-sans">{t("logSearch:entries.cut")}</Badge>}
                                </span>
                            </article>
                        ))}
                    </section>
                ))}
            </div>
            {rows.length > shown && (
                <Button variant="outline" className="justify-self-center" onClick={() => setShown(shown + PAGE)}>
                    {t("logSearch:entries.more", { count: rows.length - shown })}
                </Button>
            )}
        </>
    );
}
