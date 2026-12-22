import { type ReactNode, useMemo, useRef, useState } from "react";
import { MapPinOff } from "lucide-react";

import { placed } from "@/components/hostmap/cluster";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import type { HostPlaces, Project } from "@/lib/api";
import { plural } from "@/pages/fleet/agentUpgrades";
import { PlacesList, PlacesLoaded, PlacesMap, type Shown } from "@/pages/fleet/HostPlaces";

interface Props {
    project: Project;
    /** Offered where there is no map to show. */
    instead: ReactNode;
}

// OverviewMap is the map of the hosts in the Overview's card. The list of
// places is closed until a marker, or the count below the map, opens it.
export default function OverviewMap({ project, instead }: Props) {
    return (
        <PlacesLoaded projectID={project.id} action={instead}>
            {(data, pollMs) =>
                data.places.length === 0 ? (
                    <StateView
                        state="empty"
                        icon={<MapPinOff />}
                        title="No host has a known place"
                        description={whyNowhere(data)}
                        action={instead}
                    />
                ) : (
                    <MapWithList project={project} data={data} pollMs={pollMs} />
                )
            }
        </PlacesLoaded>
    );
}

function whyNowhere({ no_address, unknown }: HostPlaces): string {
    const why = [
        no_address.hosts > 0 && `The server sees no public address of ${plural(no_address.hosts, "host")}.`,
        unknown.hosts > 0 && `The location database does not know the address of ${plural(unknown.hosts, "host")}.`,
    ];
    return why.filter(Boolean).join(" ");
}

function MapWithList({ project, data, pollMs }: { project: Project; data: HostPlaces; pollMs: number }) {
    const places = useMemo(() => placed(data.places), [data.places]);
    const [shown, setShown] = useState<Shown | null>(null);
    const map = useRef<HTMLDivElement>(null);
    const nowhere = data.no_address.hosts + data.unknown.hosts;
    const close = () => {
        setShown(null);
        map.current?.querySelector<HTMLElement>("[role=group]")?.focus();
    };
    return (
        <div className="relative flex h-full">
            <div className="flex min-w-0 flex-1 flex-col bg-rail">
                <div ref={map} className="min-h-0 flex-1">
                    <PlacesMap places={places} shown={shown ?? "all"} onShow={setShown} pageScrolls />
                </div>
                <div className="flex flex-wrap items-center justify-between gap-x-3 px-3 py-1.5 text-xs text-text-muted">
                    <span>Approximate, by IP address. Data: GeoNames, Natural Earth.</span>
                    <Button variant="link" size="xs" className="px-0" onClick={() => setShown("all")}>
                        {plural(places.length, "place")}
                        {nowhere > 0 && `, ${plural(nowhere, "host")} not on the map`}
                    </Button>
                </div>
            </div>
            {/* Beside the map, or over it on a phone: the card keeps its size. */}
            {shown && (
                <PlacesList
                    project={project}
                    data={data}
                    places={places}
                    pollMs={pollMs}
                    shown={shown}
                    onShow={setShown}
                    onClose={close}
                    className="absolute inset-0 z-10 overflow-y-auto bg-main sm:static sm:w-72 sm:shrink-0 sm:border-l sm:border-border"
                />
            )}
        </div>
    );
}
