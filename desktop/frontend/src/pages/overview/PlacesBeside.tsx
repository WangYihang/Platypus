import type { ReactNode } from "react";

import type { PlacedHosts } from "@/components/hostmap/cluster";
import OpenAlerts from "@/components/hostmap/OpenAlerts";
import { hostCount, listed, openAlerts, placeName, placePrecision, placeRegion } from "@/components/hostmap/placeName";
import LoadMoreButton from "@/components/LoadMoreButton";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useT } from "@/i18n";
import type { HostCount, HostPlaces, Project } from "@/lib/api";
import { cn } from "@/lib/cn";
import { useShowMore } from "@/lib/queries/showMore";
import { severityRank, worse } from "@/lib/severity";
import { useIsPhone } from "@/lib/useMediaQuery";
import { ELSEWHERE, Heading, PlaceHosts, type Shown, useFocusOnShown } from "@/pages/fleet/HostPlaces";

/** The id of the line for all hosts that are at no place. */
const NOWHERE = "nowhere";
/** On a phone the page scrolls, not the list. */
const ON_A_PHONE = 6;

interface Props {
    project: Project;
    data: HostPlaces;
    places: PlacedHosts[];
    pollMs: number;
    shown: Shown;
    onShow: (shown: Shown) => void;
}

/** PlacesBeside is the list beside the map: the places in numbers, those where
 *  something is wrong first, or the hosts of the one that is open. */
export default function PlacesBeside({ project, data, places, pollMs, shown, onShow }: Props) {
    const t = useT();
    const list = useFocusOnShown(shown);
    const back = () => onShow("all");
    const some = shown === "all" || "place" in shown ? places : places.filter((p) => shown.places.includes(p.id));
    return (
        <section ref={list} aria-label={t("topology:places.title")}>
            {shown !== "all" && "place" in shown ? (
                hostsOf(shown.place, data).map((id) => (
                    <PlaceHosts key={id} project={project} id={id} place={places.find((p) => p.id === id)} pollMs={pollMs} onBack={back} />
                ))
            ) : (
                <>
                    {shown !== "all" && <Heading title={t("topology:places.close", { count: some.length })} onBack={back} />}
                    <Numbers places={some} alerts={saysAlerts(data)} nowhere={shown === "all" ? nowhere(data) : undefined} onOpen={(place) => onShow({ place })} />
                </>
            )}
        </section>
    );
}

/** A server before v2.3, which the desktop app may be connected to, does not count them. */
const saysAlerts = ({ no_address }: HostPlaces) => "alerts" in no_address;

/** What the server lists the hosts of a line under. */
const hostsOf = (place: string, data: HostPlaces) =>
    place === NOWHERE ? ELSEWHERE.filter(({ id }) => data[id].hosts > 0).map(({ id }) => id) : [place];

function nowhere({ no_address: a, unknown: b }: HostPlaces): HostCount | undefined {
    if (a.hosts + b.hosts === 0) return undefined;
    return { hosts: a.hosts + b.hosts, online: a.online + b.online, alerts: a.alerts + b.alerts, worst_alert: worse(a.worst_alert, b.worst_alert) };
}

const offline = (c: HostCount) => c.hosts - c.online;
/** The severity of the worst alert goes before offline hosts, and these before nothing. */
const wrong = (c: HostCount) => severityRank(c.worst_alert) || (offline(c) > 0 ? 0.5 : 0);

const NUMBER = "w-13 px-0 pr-1 text-right tabular-nums last:w-16 last:pr-4";
const HEAD = "h-8 text-xs font-normal text-text-muted";

function Numbers({ places, alerts, nowhere, onOpen }: { places: PlacedHosts[]; alerts: boolean; nowhere?: HostCount; onOpen: (place: string) => void }) {
    const t = useT();
    const phone = useIsPhone();
    const { visible, remaining, more } = useShowMore([...places].sort((a, b) => wrong(b) - wrong(a)), phone, phone ? ON_A_PHONE : undefined);
    return (
        <>
            <Table className="table-fixed" containerClassName="overflow-visible">
                <TableHeader className="sticky top-0 z-10 bg-main">
                    <TableRow className="hover:bg-transparent">
                        <TableHead className={cn(HEAD, "pl-4")}>{t("overview:places.place")}</TableHead>
                        <TableHead className={cn(HEAD, NUMBER)}>{t("overview:places.hosts")}</TableHead>
                        <TableHead className={cn(HEAD, NUMBER)}>{t("overview:places.offline")}</TableHead>
                        {alerts && <TableHead className={cn(HEAD, NUMBER)}>{t("overview:places.alerts")}</TableHead>}
                    </TableRow>
                </TableHeader>
                <TableBody>
                    {visible.map((p) => (
                        <Line key={p.id} id={p.id} name={placeName(p)} where={listed(t, placeRegion(p), placePrecision(p))} count={p} alerts={alerts} onOpen={onOpen} />
                    ))}
                    {nowhere && remaining === 0 && <Line id={NOWHERE} name={t("overview:places.elsewhere")} count={nowhere} alerts={alerts} onOpen={onOpen} />}
                </TableBody>
            </Table>
            {remaining > 0 && <LoadMoreButton label={t("topology:places.more")} onClick={more} />}
        </>
    );
}

interface LineProps {
    id: string;
    name: string;
    where?: string;
    count: HostCount;
    alerts: boolean;
    onOpen: (id: string) => void;
}

function Line({ id, name, where, count, alerts, onOpen }: LineProps) {
    const t = useT();
    return (
        <TableRow className="relative border-0">
            <TableCell className="p-0">
                {/* As large as the row. */}
                <Button
                    variant="ghost"
                    data-place={id}
                    title={listed(t, name, where)}
                    aria-label={listed(t, name, where, hostCount(count), openAlerts(count))}
                    onClick={() => onOpen(id)}
                    className="h-9 w-full justify-start rounded-none pr-0 pl-4 after:absolute after:inset-0 hover:bg-transparent"
                >
                    <span className={cn("truncate", id === NOWHERE && "font-normal text-text-secondary")}>{name}</span>
                </Button>
            </TableCell>
            <TableCell className={NUMBER}>{count.hosts}</TableCell>
            <Wrong n={offline(count)}>
                <span className="flex items-center justify-end gap-1.5">
                    <StatusDot tone="neutral" />
                    {offline(count)}
                </span>
            </Wrong>
            {alerts && (
                <Wrong n={count.alerts}>
                    <OpenAlerts count={count} />
                </Wrong>
            )}
        </TableRow>
    );
}

/** A number that should be none, and how it is shown if it is not. */
const Wrong = ({ n, children }: { n: number; children: ReactNode }) => (
    <TableCell className={cn(NUMBER, n > 0 ? "font-medium" : "text-text-muted")}>{n > 0 ? children : 0}</TableCell>
);
