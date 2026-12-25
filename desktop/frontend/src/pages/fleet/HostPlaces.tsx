import { type ReactNode, useEffect, useMemo, useRef } from "react";
import { ArrowLeft, MapPinOff, X } from "lucide-react";

import type { PlacedHosts } from "@/components/hostmap/cluster";
import HostMap from "@/components/hostmap/HostMap";
import OpenAlerts from "@/components/hostmap/OpenAlerts";
import { hostCount, listed, openAlerts, placeName, placePrecision, placeRegion } from "@/components/hostmap/placeName";
import HostLink from "@/components/HostLink";
import LoadMoreButton from "@/components/LoadMoreButton";
import OsName from "@/components/OsName";
import StateView from "@/components/StateView";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import type { HostCount, HostPlaces, Project } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { DECIDED, useHostPages, useHostPlaces } from "@/lib/queries/hosts";
import { useShowMore } from "@/lib/queries/showMore";
import { only } from "@/lib/list";
import { hostState } from "@/lib/time";

import { useFleetPollMs } from "./fleetPolling";
import { useT } from "@/i18n";

// The parts of the map of the hosts that its page (MapPanel) and the
// Overview share; each lays them out itself.

/** What the list of places shows: every place, the places of one marker, or
 *  the hosts of one place, a real one or one of ELSEWHERE. */
export type Shown = "all" | { places: readonly string[] } | { place: string };

/** Hosts that are at no place, by the id the server lists them under. */
export const ELSEWHERE = [
    { id: "no_address", name: "topology:elsewhere.noAddress", hint: "topology:elsewhere.noAddressWhy" },
    { id: "unknown", name: "topology:elsewhere.unknown", hint: "topology:elsewhere.unknownWhy" },
] as const;

/** PlacesLoaded has the project's places, kept up to date, or says why there
 *  are none. action is offered when there is no location database. */
export function PlacesLoaded({
    projectID,
    action,
    children,
}: {
    projectID: string;
    action?: ReactNode;
    children: (data: HostPlaces, pollMs: number) => ReactNode;
}) {
    const t = useT();
    const pollMs = useFleetPollMs();
    const { data, error, refetch } = useHostPlaces(projectID, pollMs);
    if (!data) return <StateView state="loading" what={t("topology:map.what")} error={error} onRetry={refetch} />;
    if (data.database) return children(data, pollMs);
    return (
        <StateView
            state="empty"
            icon={<MapPinOff />}
            title={t("topology:map.noDatabase")}
            description={t("topology:map.noDatabaseWhy")}
            action={action}
        />
    );
}

/** PlacesMap is the map, on which a marker opens its places in the list. */
export function PlacesMap({
    places,
    shown,
    onShow,
    pageScrolls,
    kind,
}: {
    places: readonly PlacedHosts[];
    shown: Shown;
    onShow: (shown: Shown) => void;
    pageScrolls?: boolean;
    kind?: "flat" | "globe";
}) {
    const selected = useMemo(() => {
        if (shown === "all") return [];
        return "place" in shown ? [shown.place] : shown.places;
    }, [shown]);
    return (
        <HostMap
            places={places}
            selected={selected}
            pageScrolls={pageScrolls}
            kind={kind}
            onOpen={(opened) => {
                const one = only(opened);
                onShow(one ? { place: one.id } : { places: opened.map((p) => p.id) });
            }}
        />
    );
}

/** What was pressed to change the list may be gone: the focus goes on at the
 *  new heading, which also brings it into sight on a phone, or without one at
 *  the place that was open. opened says that the user opened the list itself. */
export function useFocusOnShown(shown: Shown, opened = false) {
    const list = useRef<HTMLElement>(null);
    const was = useRef(opened ? null : shown);
    useEffect(() => {
        const before = was.current;
        was.current = shown;
        if (before === shown) return;
        const left = before && before !== "all" && "place" in before ? before.place : undefined;
        const rows = [...(list.current?.querySelectorAll<HTMLElement>("[data-place]") ?? [])];
        (list.current?.querySelector("h2") ?? rows.find((r) => r.dataset.place === left) ?? rows[0])?.focus();
    }, [shown]);
    return list;
}

/** PlacesList is the places, or the hosts of one. With onClose it was opened
 *  by the user and can be closed. */
export function PlacesList({
    project,
    data,
    places,
    pollMs,
    shown,
    onShow,
    onClose,
    className,
}: {
    project: Pick<Project, "id" | "slug">;
    data: HostPlaces;
    places: PlacedHosts[];
    pollMs: number;
    shown: Shown;
    onShow: (shown: Shown) => void;
    onClose?: () => void;
    className: string;
}) {
    const t = useT();
    const list = useFocusOnShown(shown, onClose !== undefined);
    const some = shown === "all" ? null : shown;
    const back = some ? () => onShow("all") : undefined;
    return (
        <section ref={list} aria-label={t("topology:places.title")} className={className}>
            {some && "place" in some ? (
                <PlaceHosts
                    project={project}
                    id={some.place}
                    place={places.find((p) => p.id === some.place)}
                    pollMs={pollMs}
                    onBack={back}
                    onClose={onClose}
                />
            ) : (
                <PlaceList
                    data={data}
                    places={some ? places.filter((p) => some.places.includes(p.id)) : places}
                    onOpen={(place) => onShow({ place })}
                    onBack={back}
                    onClose={onClose}
                />
            )}
        </section>
    );
}

function PlaceList({
    data,
    places,
    onOpen,
    onBack,
    onClose,
}: {
    data: HostPlaces;
    places: PlacedHosts[];
    onOpen: (id: string) => void;
    /** Back to all places: only those of one marker are listed. */
    onBack?: () => void;
    onClose?: () => void;
}) {
    const t = useT();
    const some = onBack !== undefined;
    const { visible, remaining, more } = useShowMore(places, some);

    return (
        <>
            {some ? (
                <Heading title={t("topology:places.close", { count: places.length })} onBack={onBack} onClose={onClose} />
            ) : (
                <Heading
                    title={t("topology:places.count", { count: places.length })}
                    note={places.length === 0 ? t("topology:places.none") : undefined}
                    onClose={onClose}
                />
            )}
            <ul>
                {visible.map((p) => (
                    <PlaceRow
                        key={p.id}
                        name={placeName(p)}
                        detail={listed(t, placeRegion(p), placePrecision(p))}
                        count={p}
                        onOpen={() => onOpen(p.id)}
                    />
                ))}
            </ul>
            {remaining > 0 && <LoadMoreButton label={t("topology:places.more")} onClick={more} />}
            {!some && (data.no_address.hosts > 0 || data.unknown.hosts > 0) && (
                <>
                    <h2 className="border-t border-border px-4 pt-3 pb-1 text-xs text-text-muted">{t("topology:elsewhere.title")}</h2>
                    <ul>
                        {ELSEWHERE.filter(({ id }) => data[id].hosts > 0).map(({ id, name }) => (
                            <PlaceRow key={id} name={t(name)} count={data[id]} onOpen={() => onOpen(id)} />
                        ))}
                    </ul>
                </>
            )}
        </>
    );
}

export function Heading({
    title,
    note,
    onBack,
    onClose,
}: {
    title: string;
    note?: string;
    onBack?: () => void;
    onClose?: () => void;
}) {
    const t = useT();
    return (
        <div className="sticky top-0 z-10 flex items-start gap-2 border-b border-border bg-main px-4 py-3">
            {onBack && (
                <Button variant="ghost" size="icon-xs" aria-label={t("topology:places.all")} title={t("topology:places.all")} onClick={onBack}>
                    <ArrowLeft />
                </Button>
            )}
            <div className="min-w-0 flex-1">
                <h2 tabIndex={-1} className="text-sm font-semibold break-words text-text-primary outline-none">{title}</h2>
                {note && <p className="text-xs text-text-muted">{note}</p>}
            </div>
            {onClose && (
                <Button variant="ghost" size="icon-xs" aria-label={t("topology:places.dismiss")} title={t("common:actions.close")} onClick={onClose}>
                    <X />
                </Button>
            )}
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
    const t = useT();
    return (
        <li>
            <Button
                variant="ghost"
                aria-label={listed(t, name, detail, hostCount(count), openAlerts(count))}
                className="h-auto w-full justify-start rounded-none px-4 py-2 text-left font-normal whitespace-normal"
                onClick={onOpen}
            >
                <StatusDot tone={count.online > 0 ? "success" : "neutral"} />
                <span className="min-w-0 flex-1">
                    <span className="block break-words text-text-primary">{name}</span>
                    {detail && <span className="block text-xs text-text-muted">{detail}</span>}
                </span>
                {count.alerts > 0 && <OpenAlerts count={count} />}
                <span className="text-xs text-text-secondary tabular-nums">
                    {count.online < count.hosts
                        ? t("topology:places.online", { online: count.online, all: count.hosts })
                        : count.hosts}
                </span>
            </Button>
        </li>
    );
}

// PlaceHosts are the hosts of a place, page by page.
export function PlaceHosts({
    project,
    id,
    place,
    pollMs,
    onBack,
    onClose,
}: {
    project: Pick<Project, "id" | "slug">;
    id: string;
    place?: PlacedHosts;
    pollMs: number;
    onBack?: () => void;
    onClose?: () => void;
}) {
    const t = useT();
    const page = useHostPages(project.id, { place: id, status: DECIDED, sort: "hostname" }, pollMs);
    const elsewhere = ELSEWHERE.find((e) => e.id === id);
    // Its last host may have left or moved while it was open.
    const title = place ? placeName(place) : t(elsewhere?.name ?? "topology:places.this");
    const note = place
        ? listed(t, placeRegion(place), placePrecision(place), hostCount(place))
        : elsewhere && t(elsewhere.hint);
    return (
        <>
            <Heading title={title} note={note} onBack={onBack} onClose={onClose} />
            {!page.items && <StateView state="loading" what={t("topology:places.hostsWhat")} error={page.error} onRetry={page.refetch} />}
            {page.items?.length === 0 && <StateView state="empty" title={t("topology:places.gone")} />}
            <ul aria-label={t("topology:places.hostsIn", { place: title })}>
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
