import type * as api from "@/lib/api/schema.gen";

import { texts } from "../texts";
import { language } from "@/i18n";
import { DAY } from "../world/time";
import { perProject } from "../world/world";
import { USER } from "./about";
import { current } from "./alerts";
import { previewHostMessage } from "./host_preview";
import { STARTED } from "./project";
import { P, Refusal, type Routes } from "./server";

const made = (STARTED + 3 * DAY + 512) * 1000;
const phones = perProject(({ id, channel }): api.AlertChannelView => ({
    id: "channel-phone", project_id: id, kind: "ntfy", name: channel, language: language(), time_zone: "Asia/Shanghai", enabled: true, events: ["host.pending"], host_events: false, settings: ["server", "topic"], target: "ntfy.example.com", created_at_ms: made, updated_at_ms: made,
    updated_by: USER.id, updated_by_name: USER.username,
}));

const ofServer = (): api.AlertChannelView => ({
    id: "channel-server", kind: "email", name: texts(language()).serverChannel, language: language(), time_zone: "Asia/Shanghai", enabled: true, least_severity: "critical", events: [], host_events: true, settings: ["recipients"], target: "ops@example.com", created_at_ms: made, updated_at_ms: made,
    updated_by: USER.id, updated_by_name: USER.username,
});

function deliveries(project?: string): api.AlertChannelDelivery[] {
    return current(project).filter((a) => a.deliveries?.length).map((a) => ({ id: a.deliveries![0]!.id!, attempts: 1, created_at_ms: a.opened_at_ms, finished_at_ms: a.opened_at_ms + 1840, state: "sent", opened: 1, resolved: 0, events: 0, hosts_offline: 0, hosts_online: 0, taken: 0, released: 0, weekly_summary: false }));
}

const ADMIN = "/api/v1/admin/alert_channels";

const nothingIsSent = () => {
    throw new Refusal(400, "unsupported", texts(language()).nothingIsSent);
};

export const alertChannelRoutes: Routes = {
    [`GET ${P}/alert_channels`]: ({ at }): api.AlertChannelsPage => ({ channels: [{ ...phones(at.project), last_ok_at_ms: deliveries(at.project)[0]?.finished_at_ms }], server_channels: [ofServer()].map(({ name, kind, least_severity, host_events, events }) => ({ name, kind, least_severity, host_events, events })), server_bot: false, unavailable: {} }),
    [`GET ${ADMIN}`]: (): api.AlertChannelsPage => ({ channels: [ofServer()], server_bot: false, unavailable: {} }),
    [`GET ${ADMIN}/:channel/deliveries`]: (): api.AlertChannelDeliveriesPage => ({ deliveries: [] }),
    [`GET ${P}/alert_channels/:channel/deliveries`]: ({ at }): api.AlertChannelDeliveriesPage => ({ deliveries: deliveries(at.project) }),
    [`PATCH ${P}/alert_channels/:channel`]: async (c) => {
        const { enabled, name, events, time_zone, weekly_summary } = await c.json<api.AlertChannelFields>();
        const phone = phones(c.at.project);
        return Object.assign(phone, { enabled: enabled ?? phone.enabled, name: name ?? phone.name, events: events ?? phone.events, time_zone: time_zone ?? phone.time_zone, weekly_summary: weekly_summary ? (weekly_summary.every ? weekly_summary : undefined) : phone.weekly_summary });
    },
    [`POST ${ADMIN}/preview`]: previewHostMessage,
    [`POST ${P}/alert_channels/preview`]: previewHostMessage,
    [`POST ${ADMIN}`]: nothingIsSent,
    [`DELETE ${ADMIN}/:channel`]: nothingIsSent,
    [`POST ${ADMIN}/:channel/test`]: nothingIsSent,
    [`POST ${P}/alert_channels`]: nothingIsSent,
    [`DELETE ${P}/alert_channels/:channel`]: nothingIsSent,
    [`POST ${P}/alert_channels/:channel/test`]: nothingIsSent,
};
