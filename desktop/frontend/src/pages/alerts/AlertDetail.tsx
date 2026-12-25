import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import { Button } from "@/components/ui/button";
import { hostHref, scriptHref } from "@/layout/nav";
import type { Alert } from "@/lib/api";
import { inventoryLabel } from "@/lib/inventoryKinds";
import { written } from "@/lib/nouns";
import { ruleName, sentences } from "@/lib/sentence";
import { absoluteTimestamp, clockTime } from "@/lib/time";
import AroundLink from "@/pages/host/timeline/AroundLink";
import { HOST_VIEWS } from "@/pages/host/views";

import AlertDeliveries from "./AlertDeliveries";
import { kindOf } from "./kinds";
import Comments from "./people/Comments";
import Holder from "./people/Holder";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";
import { personName } from "@/lib/personName";

const at = (ms: number) => <span title={absoluteTimestamp(new Date(ms))}>{clockTime(ms)}</span>;

// AlertDetail is an alert in full, beneath its row, with the way to what
// it is about.
export default function AlertDetail({ alert: a, slug, mayAct }: { alert: Alert; slug: string; mayAct: boolean }) {
    const t = useT();
    const view = HOST_VIEWS.find((v) => v.key === kindOf(a.kind)?.view);
    return (
        <div className="grid gap-4">
            <Holder alert={a} mayTake={mayAct} />
            <Comments alert={a} slug={slug} />
            <DataList
                items={[
                    ...(a.detail ? [{ label: t("common:table.details"), value: <span className="whitespace-pre-line">{sentences(a.detail, a.texts?.detail)}</span> }] : []),
                    ...(a.collecting
                        ? [
                              {
                                  label: t("alerts:detail.collecting"),
                                  value: (
                                      <Trans
                                          k="alerts:detail.collectingUntil"
                                          values={{ kinds: a.collecting.kinds.map(inventoryLabel).join(t("common:listComma")) }}
                                          parts={{ time: at(a.collecting.until_ms) }}
                                      />
                                  ),
                              },
                          ]
                        : []),
                    { label: t("alerts:column.rule"), value: ruleName(a.kind, a.rule_name, a.default_name) },
                    { label: t("alerts:detail.firstSeen"), value: at(a.opened_at_ms) },
                    { label: t("alerts:column.lastSeen"), value: at(a.last_seen_at_ms) },
                    { label: t("alerts:column.times"), value: written(a.count) },
                    ...(a.acknowledged_at_ms
                        ? [
                              {
                                  label: t("alerts:state.acknowledged"),
                                  value: (
                                      <Trans
                                          k="alerts:detail.acknowledgedBy"
                                          values={{ who: personName(t, a.acknowledged_by_name) }}
                                          parts={{ time: at(a.acknowledged_at_ms) }}
                                      />
                                  ),
                              },
                          ]
                        : []),
                    ...(a.resolved_at_ms
                        ? [
                              {
                                  label: t("alerts:state.resolved"),
                                  value: (
                                      <Trans
                                          k="alerts:detail.resolvedWhy"
                                          values={{ why: sentences(a.resolved_reason ?? "", a.texts?.resolved_reason) }}
                                          parts={{ time: at(a.resolved_at_ms) }}
                                      />
                                  ),
                              },
                          ]
                        : []),
                ]}
            />
            <AlertDeliveries alertID={a.id} />
            <div className="flex flex-wrap gap-2">
                {a.script_id && (
                    <Button asChild size="sm" variant="outline">
                        <Link to={scriptHref(slug, a.script_id)}>{t("alerts:detail.openScript")}</Link>
                    </Button>
                )}
                {a.host_id && <AroundLink slug={slug} hostID={a.host_id} at={a.opened_at_ms / 1000} failed={view?.key === "logins"} />}
                {view && (
                    <Button asChild size="sm" variant="outline">
                        <Link to={hostHref(slug, a.host_id, view.key)}>{t("alerts:detail.openHost", { view: view.title })}</Link>
                    </Button>
                )}
            </div>
        </div>
    );
}
