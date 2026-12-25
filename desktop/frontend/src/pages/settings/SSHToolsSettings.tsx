import { useQuery, useQueryClient } from "@tanstack/react-query";

import Card from "@/components/Card";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { getSSHPolicy, setSSHPolicy } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

import FeatureSwitch from "./FeatureSwitch";

// SSHToolsSettings is whether members may use their own ssh with the
// project's hosts (#669). Everyone in the project may read it.
export default function SSHToolsSettings() {
    const t = useT();
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const queryClient = useQueryClient();
    const { data: policy, error, refetch } = useQuery({
        queryKey: qk.sshPolicy(project.id),
        queryFn: () => getSSHPolicy(project.id),
    });
    if (!policy) return <StateView state="loading" error={error} onRetry={refetch} />;

    const canChange = access.can("projects:settings");
    return (
        <div className="grid max-w-180 gap-4">
            {access.known && !canChange && <Alert>{access.need("projects:settings")}{t("common:fullStop")}</Alert>}
            <Card header={t("sshTools:policy.title")}>
                <FeatureSwitch
                    id="ssh-tools"
                    label={t("sshTools:policy.switch")}
                    what={t("sshTools:policy.what")}
                    checked={policy.enabled}
                    canChange={canChange}
                    on={t("sshTools:policy.on")}
                    off={t("sshTools:policy.off")}
                    confirm={{
                        title: t("sshTools:policy.turnOff"),
                        text: t("sshTools:policy.turnOffText"),
                        button: t("sshTools:policy.turnOffButton"),
                    }}
                    onChange={async (on) => queryClient.setQueryData(qk.sshPolicy(project.id), await setSSHPolicy(project.id, on))}
                />
                <div className="pt-3 text-sm">
                    <div className="font-medium">{t("sshTools:policy.who")}</div>
                    <p className="mt-1 text-text-secondary">{t("sshTools:policy.whoText")}</p>
                </div>
            </Card>
        </div>
    );
}
