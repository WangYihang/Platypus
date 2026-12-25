import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import Card from "@/components/Card";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type TunnelPolicy, getTunnelPolicy, setTunnelPolicy } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import OpenTunnels from "@/tunnels/OpenTunnels";

import EntryList from "./EntryList";
import FeatureSwitch from "./FeatureSwitch";
import ServerOff from "./ServerOff";

type Save = (enabled: boolean, targets: string[]) => Promise<TunnelPolicy>;

// PortForwardingSettings is whether members may forward ports through the
// project's hosts, where to, and who does now (#491). Everyone in the
// project may read it.
export default function PortForwardingSettings() {
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const queryClient = useQueryClient();
    const { data: policy, error, refetch } = useQuery({
        queryKey: qk.tunnelPolicy(project.id),
        queryFn: () => getTunnelPolicy(project.id),
    });
    const t = useT();
    if (!policy) return <StateView state="loading" error={error} onRetry={refetch} />;

    const canChange = access.can("projects:settings");
    const save: Save = async (enabled, targets) => {
        const next = await setTunnelPolicy(project.id, enabled, targets);
        queryClient.setQueryData(qk.tunnelPolicy(project.id), next);
        void queryClient.invalidateQueries({ queryKey: qk.tunnels(project.id) });
        return next;
    };
    return (
        <div className="grid max-w-180 gap-4">
            {access.known && !canChange && <Alert>{access.need("projects:settings")}{t("common:fullStop")}</Alert>}
            {!policy.server_enabled && <ServerOff>{t("tunnels:policy.serverOff")}</ServerOff>}
            <SwitchCard policy={policy} save={save} canChange={canChange} />
            <TargetsCard policy={policy} save={save} canChange={canChange} />
            <OpenTunnels />
        </div>
    );
}

interface CardProps {
    policy: TunnelPolicy;
    save: Save;
    canChange: boolean;
}

const names = (policy: TunnelPolicy) => policy.targets.map((entry) => entry.target);

function SwitchCard({ policy, save, canChange }: CardProps) {
    const t = useT();
    return (
        <Card header={t("tunnels:policy.title")}>
            <FeatureSwitch
                id="port-forwarding"
                label={t("tunnels:policy.switch")}
                what={t("tunnels:policy.what")}
                checked={policy.enabled}
                canChange={canChange}
                on={t("tunnels:policy.on")}
                off={t("tunnels:policy.off")}
                confirm={{
                    title: t("tunnels:policy.turnOff"),
                    text: t("tunnels:policy.turnOffText"),
                    button: t("tunnels:policy.turnOffButton"),
                }}
                onChange={(on) => save(on, names(policy))}
            />
            <div className="pt-3 text-sm">
                <div className="font-medium">{t("tunnels:policy.who")}</div>
                <p className="mt-1 text-text-secondary">{t("tunnels:policy.whoText")}</p>
            </div>
        </Card>
    );
}

function TargetsCard({ policy, save, canChange }: CardProps) {
    const t = useT();
    const metadata = policy.targets.filter((entry) => entry.metadata).map((entry) => entry.target);
    async function add(target: string) {
        const next = await save(policy.enabled, [...names(policy), target]);
        if (next.targets.at(-1)?.metadata) toast.warning(t("tunnels:targets.addedMetadata", { target }));
        else toast.success(t("tunnels:targets.added", { target }));
    }
    async function remove(target: string) {
        await save(policy.enabled, names(policy).filter((name) => name !== target));
        toast.success(t("tunnels:targets.removed", { target }));
    }
    return (
        <Card header={t("tunnels:targets.title")}>
            <div className="grid gap-4">
                <Alert tone="warning" title={t("tunnels:targets.wide")}>
                    {t("tunnels:targets.wideText")}
                </Alert>
                <EntryList
                    names={names(policy)}
                    canChange={canChange}
                    texts={{
                        title: t("tunnels:targets.title"),
                        label: t("tunnels:targets.label"),
                        hint: t("tunnels:targets.hint"),
                        placeholder: "10.0.3.0/24:443",
                        none: t("tunnels:targets.none"),
                        duplicate: (target) => t("tunnels:targets.duplicate", { target }),
                        removeTitle: (target) => t("tunnels:targets.removeTitle", { target }),
                        removeText: t("tunnels:targets.removeText"),
                    }}
                    remark={(target) =>
                        metadata.includes(target) && (
                            <Badge tone="warning" className="whitespace-normal">
                                {t("tunnels:targets.metadata")}
                            </Badge>
                        )
                    }
                    onAdd={add}
                    onRemove={remove}
                />
            </div>
        </Card>
    );
}
