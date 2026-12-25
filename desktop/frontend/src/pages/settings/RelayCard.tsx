import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import SettingRow from "@/components/SettingRow";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useT } from "@/i18n";
import { hostHref } from "@/layout/nav";
import { getRelayPolicy, listHosts, listJoinKeys, setHostRelay, setRelayPolicy } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

// RelayCard is whether hosts of the project carry the connections of others
// that do not reach the server, and which of them never do (#595).
export default function RelayCard({ project }: { project: { id: string; slug: string } }) {
    const t = useT();
    const queryClient = useQueryClient();
    const canChange = useAccess(project.id).can("projects:settings");
    const serverAdmin = useAccess().can("admin:settings");
    const [saving, setSaving] = useState(false);
    const [turningOff, setTurningOff] = useState(false);
    const { data: policy, error, refetch } = useQuery({ queryKey: qk.relayPolicy(project.id), queryFn: () => getRelayPolicy(project.id) });
    const never = policy ? [...new Set([...policy.never_hosts, ...policy.refusing_hosts])] : [];
    if (!policy) return error ? <Card header={t("settings:relay.title")}><InlineError error={error} onRetry={refetch} /></Card> : null;

    async function turn(on: boolean) {
        queryClient.setQueryData(qk.relayPolicy(project.id), await setRelayPolicy(project.id, on));
        toast.success(t(on ? "settings:relay.on" : "settings:relay.off"));
    }
    async function turnOn() {
        setSaving(true);
        try {
            await turn(true);
        } catch (e) {
            toast.error(humanizeError(e));
        } finally {
            setSaving(false);
        }
    }

    return (
        <Card header={t("settings:relay.title")}>
            {!policy.server_enabled && (
                <Alert
                    tone={policy.enabled ? "warning" : undefined}
                    action={
                        serverAdmin && (
                            <Button asChild size="sm" variant="outline">
                                <Link to="/admin/settings">{t("settings:relay.serverSettings")}</Link>
                            </Button>
                        )
                    }
                >
                    {t("settings:relay.serverOff")}
                </Alert>
            )}
            <SettingRow
                label={t("settings:relay.switch")}
                description={t("settings:relay.what")}
                htmlFor="relay"
                borderless={never.length === 0}
            >
                <Switch
                    id="relay"
                    checked={policy.enabled}
                    disabled={!canChange || saving}
                    onCheckedChange={(on) => (on ? void turnOn() : setTurningOff(true))}
                />
            </SettingRow>
            {never.length > 0 && <NeverHosts project={project} ids={never} refusing={policy.refusing_hosts} canChange={canChange} />}
            <ConfirmDialog
                open={turningOff}
                onOpenChange={setTurningOff}
                title={t("settings:relay.turnOff")}
                description={t("settings:relay.turnOffText")}
                confirmLabel={t("settings:relay.turnOffButton")}
                destructive
                onConfirm={() => turn(false)}
            >
                {turningOff && <KeysThatSearch projectID={project.id} />}
            </ConfirmDialog>
        </Card>
    );
}

// KeysThatSearch names the join keys that work only while hosts carry others:
// those without the server's address (#680).
function KeysThatSearch({ projectID }: { projectID: string }) {
    const t = useT();
    const { data, error, refetch } = useQuery({
        queryKey: qk.joinKeysThatSearch(projectID),
        queryFn: async () => (await listJoinKeys(projectID, false)).items.filter((k) => !k.includes_server),
        enabled: useAccess(projectID).can("hosts:enroll"),
    });
    if (error) return <InlineError error={error} onRetry={refetch} />;
    if (!data?.length) return null;
    return <Alert tone="warning">{t("settings:relay.joinKeys", { keys: data.map((k) => k.description || k.key_id).join(", ") })}</Alert>;
}

interface NeverHostsProps {
    project: { id: string; slug: string };
    ids: readonly string[];
    refusing: readonly string[]; // by themselves: nobody can allow it here
    canChange: boolean;
}

function NeverHosts({ project, ids, refusing, canChange }: NeverHostsProps) {
    const t = useT();
    const queryClient = useQueryClient();
    const { data: hosts = [] } = useQuery({ queryKey: qk.hosts(project.id), queryFn: () => listHosts(project.id) });

    async function allow(id: string, name: string) {
        try {
            await setHostRelay(project.id, id, false);
            toast.success(t("host:relay.allowed", { host: name }));
        } catch (e) {
            toast.error(humanizeError(e));
        }
        void queryClient.invalidateQueries({ queryKey: qk.relayPolicy(project.id) });
    }

    return (
        <div className="pt-3 text-sm">
            <div className="font-medium">{t("settings:relay.never")}</div>
            <ul className="divide-y divide-border" aria-label={t("settings:relay.never")}>
                {ids.map((id) => {
                    const host = hosts.find((h) => h.id === id);
                    const name = host ? hostName(host) : id;
                    return (
                        <li key={id} className="flex items-center justify-between gap-2 py-1.5">
                            <Link className="min-w-0 truncate hover:underline" to={hostHref(project.slug, id)}>{name}</Link>
                            {refusing.includes(id) && <span className="text-muted-foreground">{t("settings:relay.refuses")}</span>}
                            {canChange && !refusing.includes(id) && (
                                <Button size="sm" variant="ghost" aria-label={t("settings:relay.allowNamed", { host: name })} onClick={() => void allow(id, name)}>
                                    {t("settings:relay.allow")}
                                </Button>
                            )}
                        </li>
                    );
                })}
            </ul>
        </div>
    );
}
