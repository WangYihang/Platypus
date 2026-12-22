import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowLeft, MapPinOff } from "lucide-react";

import { placed, type PlacedHosts } from "@/components/hostmap/cluster";
import HostMap from "@/components/hostmap/HostMap";
import { hostCount, placeName, placePrecision, placeRegion } from "@/components/hostmap/placeName";
import HostLink from "@/components/HostLink";
import LoadMoreButton from "@/components/LoadMoreButton";
import OsName from "@/components/OsName";
import StateView from "@/components/StateView";
import StatusDot from "@/components/StatusDot";
import Toolbar from "@/components/Toolbar";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { HostCount, HostPlaces } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { DECIDED, useHostPages, useHostPlaces } from "@/lib/queries/hosts";
import { useShowMore } from "@/lib/queries/showMore";
import { hostState } from "@/lib/time";

import { useLiveHosts } from "./fleetPolling";
import HostsViewSwitch from "./HostsViewSwitch";

// What the list beside the map shows: every place, the places of one
// marker, or the hosts of one place, a real one or one of ELSEWHERE.
type Shown = { places: readonly string[] } | { place: string } | null;

/** Hosts that are at no place, by the id the server lists them under. */
const ELSEWHERE = [
    { id: "no_address", name: "No public address", hint: "The server sees no public address of these hosts." },
    { id: "unknown", name: "Unknown place", hint: "The location database does not know where their addresses are." },
] as const;

// MapPanel is where the project's hosts are: the map, and a list of the
// same places beside it. It is loaded, with its data, when it is opened.
export default function MapPanel() {
    return (
        // The margins are PageBody's: the switch is where the list has it.
        <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto px-4 pt-1 pb-8 md:px-8">
            <Toolbar leading={<HostsViewSwitch value="hosts/map" />} />
            <Places />
        </div>
    );
}

function Places() {
    const project = useCurrentProject();
    const pollMs = useLiveHosts(project.id);
    const { data, error, refetch } = useHostPlaces(project.id, pollMs);
    if (!data) return <StateView state="loading" what="the map" error={error} onRetry={refetch} />;
    if (!data.database) return <NoDatabase />;
    // The key: one project's places never stand in for another's.
    return <MapAndList key={project.id} data={data} pollMs={pollMs} />;
}

function NoDatabase() {
    return (
        <StateView
            state="empty"
            icon={<MapPinOff />}
            title="The location database is not installed"
            description="The map finds hosts by their IP addresses, with the ip2region database. The server downloads it at its first start; without internet access, put ip2region_v4.xdb and ip2region_v6.xdb into the geo folder of its data directory and restart it."
        />
    );
}

function MapAndList({ data, pollMs }: { data: HostPlaces; pollMs: number }) {
    const places = useMemo(() => placed(data.places), [data.places]);
    const [shown, setShown] = useState<Shown>(null);
    const open = (opened: readonly PlacedHosts[]) =>
        setShown(opened.length === 1 ? { place: opened[0].id } : { places: opened.map((p) => p.id) });
    const selected = useMemo(() => (!shown ? [] : "place" in shown ? [shown.place] : shown.places), [shown]);
    // What was pressed may be gone: the focus goes on at the new heading,
    // which also brings it into sight on a phone.
    const list = useRef<HTMLElement>(null);
    const was = useRef(shown);
    useEffect(() => {
        if (was.current !== shown) list.current?.querySelector("h2")?.focus();
        was.current = shown;
    }, [shown]);
    return (
        <div className="flex flex-col gap-3 md:min-h-100 md:flex-1 md:basis-0 md:flex-row">
            <div className="h-[45vh] min-h-72 shrink-0 overflow-clip rounded-lg border border-border md:h-auto md:min-w-0 md:flex-1">
                <HostMap places={places} selected={selected} onOpen={open}>
                    <p className="pointer-events-none absolute bottom-0 left-0 rounded-tr-md bg-rail/85 px-3 py-2 text-xs text-text-muted">
                        Places come from IP addresses and are approximate; behind a proxy or VPN, a host is at its
                        exit. Data: GeoNames, Natural Earth.
                    </p>
                </HostMap>
            </div>
            <section
                ref={list}
                aria-label="Places"
                className="shrink-0 rounded-lg border border-border md:w-80 md:overflow-y-auto"
            >
                {shown && "place" in shown ? (
                    <PlaceHosts
                        id={shown.place}
                        place={places.find((p) => p.id === shown.place)}
                        pollMs={pollMs}
                        onBack={() => setShown(null)}
                    />
                ) : (
                    <PlaceList
                        data={data}
                        places={shown ? places.filter((p) => shown.places.includes(p.id)) : places}
                        some={shown !== null}
                        onOpen={(place) => setShown({ place })}
                        onBack={() => setShown(null)}
                    />
                )}
            </section>
        </div>
    );
}

function PlaceList({
    data,
    places,
    some,
    onOpen,
    onBack,
}: {
    data: HostPlaces;
    places: PlacedHosts[];
    /** Only the places of one marker are listed. */
    some: boolean;
    onOpen: (id: string) => void;
    onBack: () => void;
}) {
    const { visible, remaining, more } = useShowMore(places, some);
    const count = `${places.length} ${places.length === 1 ? "place" : "places"}`;
    return (
        <>
            {some ? (
                <Heading title={`${count} close together`} onBack={onBack} />
            ) : (
                <Heading title={count} note={places.length === 0 ? "No host has an address with a known place." : undefined} />
            )}
            <ul>
                {visible.map((p) => (
                    <PlaceRow
                        key={p.id}
                        name={placeName(p)}
                        detail={[placeRegion(p), placePrecision(p)].filter(Boolean).join(", ")}
                        count={p}
                        onOpen={() => onOpen(p.id)}
                    />
                ))}
            </ul>
            {remaining > 0 && <LoadMoreButton label="Show more" onClick={more} />}
            {!some && (data.no_address.hosts > 0 || data.unknown.hosts > 0) && (
                <>
                    <h2 className="border-t border-border px-4 pt-3 pb-1 text-xs text-text-muted">Not on the map</h2>
                    <ul>
                        {ELSEWHERE.filter(({ id }) => data[id].hosts > 0).map(({ id, name }) => (
                            <PlaceRow key={id} name={name} count={data[id]} onOpen={() => onOpen(id)} />
                        ))}
                    </ul>
                </>
            )}
        </>
    );
}

function Heading({ title, note, onBack }: { title: string; note?: string; onBack?: () => void }) {
    return (
        <div className="sticky top-0 z-10 flex items-start gap-2 border-b border-border bg-main px-4 py-3">
            {onBack && (
                <Button variant="ghost" size="icon-xs" aria-label="All places" title="All places" onClick={onBack}>
                    <ArrowLeft />
                </Button>
            )}
            <div className="min-w-0">
                <h2 tabIndex={-1} className="text-sm font-semibold break-words text-text-primary outline-none">{title}</h2>
                {note && <p className="text-xs text-text-muted">{note}</p>}
            </div>
        </div>
    );
}

function PlaceRow({
    name,
    detail,
    count,
    onOpen,
}: {
    name: string;
    detail?: string;
    count: HostCount;
    onOpen: () => void;
}) {
    return (
        <li>
            <Button
                variant="ghost"
                aria-label={[name, detail, hostCount(count)].filter(Boolean).join(", ")}
                className="h-auto w-full justify-start rounded-none px-4 py-2 text-left font-normal whitespace-normal"
                onClick={onOpen}
            >
                <StatusDot tone={count.online > 0 ? "success" : "neutral"} />
                <span className="min-w-0 flex-1">
                    <span className="block break-words text-text-primary">{name}</span>
                    {detail && <span className="block text-xs text-text-muted">{detail}</span>}
                </span>
                <span className="text-xs text-text-secondary tabular-nums">
                    {count.online < count.hosts && `${count.online} of `}
                    {count.hosts}
                    {count.online < count.hosts ? " online" : ""}
                </span>
            </Button>
        </li>
    );
}

// PlaceHosts are the hosts of a place, page by page.
function PlaceHosts({
    id,
    place,
    pollMs,
    onBack,
}: {
    id: string;
    place?: PlacedHosts;
    pollMs: number;
    onBack: () => void;
}) {
    const project = useCurrentProject();
    const page = useHostPages(project.id, { place: id, status: DECIDED, sort: "hostname" }, pollMs);
    const elsewhere = ELSEWHERE.find((e) => e.id === id);
    // Its last host may have left or moved while it was open.
    const title = place ? placeName(place) : (elsewhere?.name ?? "This place");
    const note = place
        ? [placeRegion(place), placePrecision(place), hostCount(place)].filter(Boolean).join(", ")
        : elsewhere?.hint;
    return (
        <>
            <Heading title={title} note={note} onBack={onBack} />
            {!page.items && <StateView state="loading" what="the hosts" error={page.error} onRetry={page.refetch} />}
            {page.items?.length === 0 && <StateView state="empty" title="No hosts here any more" />}
            <ul aria-label={`Hosts in ${title}`}>
                {page.items?.map((h) => (
                    <li key={h.id} className="flex items-center gap-3 px-4 py-2 text-sm">
                        <StatusDot tone={hostState(h).tone} title={hostState(h).label} />
                        <span className="min-w-0 flex-1 break-words">
                            <HostLink project={project.slug} id={h.id} name={hostName(h)} />
                            <OsName host={h} className="block text-xs text-text-muted" />
                        </span>
                    </li>
                ))}
            </ul>
            {page.hasMore && <LoadMoreButton loading={page.loadingMore} onClick={page.loadMore} />}
        </>
    );
}
