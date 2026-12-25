import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import InlineError from "@/components/InlineError";
import SettingRow from "@/components/SettingRow";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useT } from "@/i18n";
import { getDirectPolicy, setDirectPolicy } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

// DirectCard is whether files of the project may go directly between hosts and
// the computers of users (#646).
export default function DirectCard({ project }: { project: { id: string } }) {
    const t = useT();
    const queryClient = useQueryClient();
    const canChange = useAccess(project.id).can("projects:settings");
    const serverAdmin = useAccess().can("admin:settings");
    const { data: policy, error, refetch } = useQuery({ queryKey: qk.directPolicy(project.id), queryFn: () => getDirectPolicy(project.id) });
    const turn = useMutation({
        mutationFn: (on: boolean) => setDirectPolicy(project.id, on),
        onSuccess: (now) => {
            queryClient.setQueryData(qk.directPolicy(project.id), now);
            toast.success(t(now.enabled ? "settings:direct.on" : "settings:direct.off"));
        },
        onError: (e) => toast.error(humanizeError(e)),
    });
    if (!policy) return error ? <Card header={t("settings:direct.title")}><InlineError error={error} onRetry={refetch} /></Card> : null;

    return (
        <Card header={t("settings:direct.title")}>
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
            <SettingRow label={t("settings:direct.switch")} description={t("settings:direct.what")} htmlFor="direct" borderless>
                <Switch id="direct" checked={policy.enabled} disabled={!canChange || turn.isPending} onCheckedChange={(on) => turn.mutate(on)} />
            </SettingRow>
        </Card>
    );
}
