import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import Card from "@/components/Card";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type DesktopPolicy, getDesktopPolicy, setDesktopPolicy } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

import EntryList from "./EntryList";
import FeatureSwitch from "./FeatureSwitch";
import ServerOff from "./ServerOff";

// RemoteDesktopSettings is whether members may open the desktops of the
// project's hosts, and which (#645). Everyone in the project may read it.
export default function RemoteDesktopSettings() {
    const t = useT();
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const queryClient = useQueryClient();
    const { data: policy, error, refetch } = useQuery({
        queryKey: qk.desktopPolicy(project.id),
        queryFn: () => getDesktopPolicy(project.id),
    });
    if (!policy) return <StateView state="loading" error={error} onRetry={refetch} />;

    const canChange = access.can("projects:settings");
    const { enabled, clipboard, ports } = policy;
    const save = async (change: Partial<DesktopPolicy>) => {
        const next = await setDesktopPolicy(project.id, { enabled, clipboard, ports, ...change });
        queryClient.setQueryData(qk.desktopPolicy(project.id), next);
    };
    return (
        <div className="grid max-w-180 gap-4">
            {access.known && !canChange && <Alert>{access.need("projects:settings")}{t("common:fullStop")}</Alert>}
            {!policy.server_enabled && <ServerOff>{t("desktop:policy.serverOff")}</ServerOff>}
            <Card header={t("desktop:policy.title")}>
                <FeatureSwitch
                    id="remote-desktop"
                    label={t("desktop:policy.switch")}
                    what={t("desktop:policy.what")}
                    checked={enabled}
                    canChange={canChange}
                    on={t("desktop:policy.on")}
                    off={t("desktop:policy.off")}
                    confirm={{
                        title: t("desktop:policy.turnOff"),
                        text: t("desktop:policy.turnOffText"),
                        button: t("desktop:policy.turnOffButton"),
                    }}
                    onChange={(on) => save({ enabled: on })}
                />
                <FeatureSwitch
                    id="desktop-clipboard"
                    label={t("desktop:policy.clipboard")}
                    what={t("desktop:policy.clipboardWhat")}
                    checked={clipboard}
                    canChange={canChange}
                    on={t("desktop:policy.saved")}
                    off={t("desktop:policy.saved")}
                    onChange={(on) => save({ clipboard: on })}
                />
                <div className="pt-3 text-sm">
                    <div className="font-medium">{t("desktop:policy.who")}</div>
                    <p className="mt-1 text-text-secondary">{t("desktop:policy.whoText")}</p>
                </div>
            </Card>
            <Card header={t("desktop:ports.title")}>
                <p className="mb-4 text-sm text-text-secondary">{t("desktop:ports.what")}</p>
                <EntryList
                    names={ports}
                    canChange={canChange}
                    texts={{
                        title: t("desktop:ports.title"),
                        label: t("desktop:ports.label"),
                        hint: t("desktop:ports.hint"),
                        placeholder: "vnc:5900", // i18n-ignore: what to write
                        none: t("desktop:ports.none"),
                        duplicate: (name) => t("desktop:ports.duplicate", { name }),
                        removeTitle: (name) => t("desktop:ports.removeTitle", { name }),
                        removeText: t("desktop:ports.removeText"),
                    }}
                    onAdd={async (name) => {
                        await save({ ports: [...ports, name] });
                        toast.success(t("desktop:ports.added", { name }));
                    }}
                    onRemove={async (name) => {
                        await save({ ports: ports.filter((port) => port !== name) });
                        toast.success(t("desktop:ports.removed", { name }));
                    }}
                />
            </Card>
        </div>
    );
}
