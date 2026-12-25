import { type ReactNode, useMemo, useState } from "react";
import { MapPinOff } from "lucide-react";

import { placed } from "@/components/hostmap/cluster";
import StateView from "@/components/StateView";
import { t, useT } from "@/i18n";
import type { HostPlaces, Project } from "@/lib/api";
import { PlacesLoaded, PlacesMap, type Shown } from "@/pages/fleet/HostPlaces";

import PlacesBeside from "./PlacesBeside";

interface Props {
    project: Project;
    kind: "flat" | "globe";
    /** Offered where there is no map to show. */
    instead: ReactNode;
}

// OverviewMap is the map of the hosts in the Overview's card, with the places
// beside it, or below it on a phone.
export default function OverviewMap({ project, kind, instead }: Props) {
    const t = useT();
    return (
        <PlacesLoaded projectID={project.id} action={instead}>
            {(data, pollMs) =>
                data.places.length === 0 ? (
                    <StateView
                        state="empty"
                        icon={<MapPinOff />}
                        title={t("overview:map.none")}
                        description={whyNowhere(data)}
                        action={instead}
                    />
                ) : (
                    <MapWithList project={project} kind={kind} data={data} pollMs={pollMs} />
                )
            }
        </PlacesLoaded>
    );
}

function whyNowhere({ no_address, unknown }: HostPlaces): string {
    const why = [
        no_address.hosts > 0 && t("overview:map.noAddress", { count: no_address.hosts }),
        unknown.hosts > 0 && t("overview:map.unknown", { count: unknown.hosts }),
    ];
    return why.filter(Boolean).join(t("common:space"));
}

function MapWithList({ project, kind, data, pollMs }: { project: Project; kind: "flat" | "globe"; data: HostPlaces; pollMs: number }) {
    const t = useT();
    const places = useMemo(() => placed(data.places), [data.places]);
    const [shown, setShown] = useState<Shown>("all");
    return (
        <div className="flex h-full flex-col sm:flex-row">
            <div className="flex h-68 min-w-0 shrink-0 flex-col bg-rail sm:h-auto sm:flex-1">
                <div className="min-h-0 flex-1">
                    <PlacesMap places={places} shown={shown} onShow={setShown} kind={kind} pageScrolls />
                </div>
                <p className="px-3 py-1.5 text-xs text-text-muted">{t("overview:map.source")}</p>
            </div>
            <div className="border-t border-border sm:w-76 sm:shrink-0 sm:overflow-y-auto sm:border-t-0 sm:border-l">
                <PlacesBeside project={project} data={data} places={places} pollMs={pollMs} shown={shown} onShow={setShown} />
            </div>
        </div>
    );
}
