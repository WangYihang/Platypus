import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import SettingRow from "@/components/SettingRow";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useT } from "@/i18n";
import { getJoinPolicy, setJoinPolicy } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

// JoinCard is whether new hosts can join the project by themselves with a key (#680).
export default function JoinCard({ project }: { project: { id: string; slug: string } }) {
    const t = useT();
    const queryClient = useQueryClient();
    const { can } = useAccess(project.id);
    const [saving, setSaving] = useState(false);
    const [turningOff, setTurningOff] = useState(false);
    const { data: policy, error, refetch } = useQuery({ queryKey: qk.joinPolicy(project.id), queryFn: () => getJoinPolicy(project.id) });
    if (!policy) return error ? <Card header={t("settings:join.title")}><InlineError error={error} onRetry={refetch} /></Card> : null;

    async function turn(on: boolean) {
        queryClient.setQueryData(qk.joinPolicy(project.id), await setJoinPolicy(project.id, on));
        toast.success(t(on ? "settings:join.on" : "settings:join.off"));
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
        <Card
            header={t("settings:join.title")}
            actions={
                policy.enabled && can("hosts:enroll") && (
                    <Button asChild size="sm" variant="outline">
                        <Link to={`/projects/${project.slug}/hosts/enrollment/join-keys`}>{t("settings:join.keys")}</Link>
                    </Button>
                )
            }
        >
            <SettingRow label={t("settings:join.switch")} description={t("settings:join.what")} htmlFor="join" borderless>
                <Switch
                    id="join"
                    checked={policy.enabled}
                    disabled={!can("projects:settings") || saving}
                    onCheckedChange={(on) => (on ? void turnOn() : setTurningOff(true))}
                />
            </SettingRow>
            <ConfirmDialog
                open={turningOff}
                onOpenChange={setTurningOff}
                title={t("settings:join.turnOff")}
                description={t("settings:join.turnOffText")}
                confirmLabel={t("settings:join.turnOffButton")}
                destructive
                onConfirm={() => turn(false)}
            />
        </Card>
    );
}
