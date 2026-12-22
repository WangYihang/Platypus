import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import { Button } from "@/components/ui/button";
import { hostHref } from "@/layout/nav";
import type { Alert } from "@/lib/api";
import { inventoryLabel } from "@/lib/inventoryKinds";
import { absoluteTimestamp, clockTime } from "@/lib/time";
import AroundLink from "@/pages/host/timeline/AroundLink";
import { HOST_VIEWS } from "@/pages/host/views";

import AlertDeliveries from "./AlertDeliveries";
import { kindOf } from "./kinds";

const at = (ms: number) => <span title={absoluteTimestamp(new Date(ms))}>{clockTime(ms)}</span>;

// AlertDetail is an alert in full, beneath its row, with the way to what
// it is about.
export default function AlertDetail({ alert: a, slug }: { alert: Alert; slug: string }) {
    const view = HOST_VIEWS.find((v) => v.key === kindOf(a.kind)?.view);
    return (
        <div className="grid gap-3">
            <DataList
                items={[
                    ...(a.detail ? [{ label: "Details", value: <span className="whitespace-pre-line">{a.detail}</span> }] : []),
                    ...(a.collecting
                        ? [
                              {
                                  label: "Collecting",
                                  value: (
                                      <>
                                          {a.collecting.kinds.map(inventoryLabel).join(", ")}: every hour until{" "}
                                          {at(a.collecting.until_ms)}, or until the alert is acknowledged.
                                      </>
                                  ),
                              },
                          ]
                        : []),
                    { label: "Rule", value: a.rule_name },
                    { label: "First seen", value: at(a.opened_at_ms) },
                    { label: "Last seen", value: at(a.last_seen_at_ms) },
                    { label: "Times", value: a.count.toLocaleString("en-US") },
                    ...(a.acknowledged_at_ms
                        ? [
                              {
                                  label: "Acknowledged",
                                  value: (
                                      <>
                                          {at(a.acknowledged_at_ms)} by {a.acknowledged_by_name || "a deleted user"}
                                      </>
                                  ),
                              },
                          ]
                        : []),
                    ...(a.resolved_at_ms
                        ? [
                              {
                                  label: "Resolved",
                                  value: (
                                      <>
                                          {at(a.resolved_at_ms)}. {a.resolved_reason}
                                      </>
                                  ),
                              },
                          ]
                        : []),
                ]}
            />
            <AlertDeliveries alertID={a.id} />
            <div className="flex flex-wrap gap-2">
                <AroundLink slug={slug} hostID={a.host_id} at={a.opened_at_ms / 1000} failed={view?.key === "logins"} />
                {view && (
                    <Button asChild size="sm" variant="outline">
                        <Link to={hostHref(slug, a.host_id, view.key)}>Open the host’s {view.title}</Link>
                    </Button>
                )}
            </div>
        </div>
    );
}
