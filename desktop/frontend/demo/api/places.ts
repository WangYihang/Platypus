import type * as api from "@/lib/api/schema.gen";
import { worse } from "@/lib/severity";

import type { Host } from "../world/host";

const NONE: api.HostCount = { hosts: 0, online: 0, alerts: 0 };

/** Where hosts are; alerts are the open ones of the project. */
export function places(hosts: Host[], alerts: api.AlertView[]): api.HostPlacesResult {
    const groups = [...Map.groupBy(hosts, placeID)].sort(([, a], [, b]) => b.length - a.length);
    return {
        database: true, no_address: NONE, unknown: NONE, through_others: 0,
        places: groups.map(([id, there]) => {
            const { city, province, country, code, lat, lon } = there[0]!.facts.place;
            const open = alerts.filter((a) => there.some((h) => h.id === a.host_id));
            return {
                id, city, province, country, country_code: code, lat, lon, precision: "city" as const,
                hosts: there.length, online: there.filter((h) => h.online).length,
                alerts: open.length, worst_alert: open.reduce<api.HostCount["worst_alert"]>((worst, a) => worse(worst, a.severity), undefined),
            };
        }),
    };
}

export const placeID = ({ facts: { place } }: Host) => `${place.code}|${place.province}|${place.city}`;
