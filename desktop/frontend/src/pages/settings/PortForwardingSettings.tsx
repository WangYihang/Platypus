import { type FormEvent, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import ConfirmDialog from "@/components/ConfirmDialog";
import Field from "@/components/Field";
import SettingRow from "@/components/SettingRow";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useT } from "@/i18n";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type TunnelPolicy, getTunnelPolicy, setTunnelPolicy } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import OpenTunnels from "@/tunnels/OpenTunnels";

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
            {access.known && !canChange && <Alert>{access.need("projects:settings")}.</Alert>}
            {!policy.server_enabled && <ServerOff />}
            <SwitchCard policy={policy} save={save} canChange={canChange} />
            <TargetsCard policy={policy} save={save} canChange={canChange} />
            <OpenTunnels />
        </div>
    );
}

function ServerOff() {
    const t = useT();
    const admin = useAccess().can("admin:settings");
    return (
        <Alert
            tone="warning"
            action={
                admin && (
                    <Button asChild size="sm" variant="outline">
                        <Link to="/admin/settings">{t("tunnels:policy.serverSettings")}</Link>
                    </Button>
                )
            }
        >
            {t("tunnels:policy.serverOff")}
        </Alert>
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
    const [saving, setSaving] = useState(false);
    const [turningOff, setTurningOff] = useState(false);

    async function turnOn() {
        setSaving(true);
        try {
            await save(true, names(policy));
            toast.success(t("tunnels:policy.on"));
        } catch (e) {
            toast.error(humanizeError(e));
        } finally {
            setSaving(false);
        }
    }
    async function turnOff() {
        await save(false, names(policy));
        toast.success(t("tunnels:policy.off"));
    }

    return (
        <Card header={t("tunnels:policy.title")}>
            <SettingRow label={t("tunnels:policy.switch")} description={t("tunnels:policy.what")} htmlFor="port-forwarding">
                <Switch
                    id="port-forwarding"
                    checked={policy.enabled}
                    disabled={!canChange || saving}
                    onCheckedChange={(on) => (on ? void turnOn() : setTurningOff(true))}
                />
            </SettingRow>
            <div className="pt-3 text-sm">
                <div className="font-medium">{t("tunnels:policy.who")}</div>
                <p className="mt-1 text-text-secondary">{t("tunnels:policy.whoText")}</p>
            </div>
            <ConfirmDialog
                open={turningOff}
                onOpenChange={setTurningOff}
                title={t("tunnels:policy.turnOff")}
                description={t("tunnels:policy.turnOffText")}
                confirmLabel={t("tunnels:policy.turnOffButton")}
                destructive
                onConfirm={turnOff}
            />
        </Card>
    );
}

function TargetsCard({ policy, save, canChange }: CardProps) {
    const t = useT();
    const [removing, setRemoving] = useState<string | null>(null);

    async function remove() {
        await save(policy.enabled, names(policy).filter((target) => target !== removing));
        toast.success(t("tunnels:targets.removed", { target: removing ?? "" }));
    }

    return (
        <Card header={t("tunnels:targets.title")}>
            <div className="grid gap-4">
                <Alert tone="warning" title={t("tunnels:targets.wide")}>
                    {t("tunnels:targets.wideText")}
                </Alert>
                {canChange && <AddTarget policy={policy} save={save} />}
                {policy.targets.length === 0 && <p className="text-sm text-text-secondary">{t("tunnels:targets.none")}</p>}
                <ul className="divide-y divide-border empty:hidden" aria-label={t("tunnels:targets.title")}>
                    {policy.targets.map(({ target, metadata }) => (
                        <li key={target} className="flex items-center justify-between gap-3 py-2">
                            <div className="grid min-w-0 justify-items-start gap-1">
                                <span className="font-mono text-xs break-all">{target}</span>
                                {metadata && (
                                    <Badge tone="warning" className="whitespace-normal">
                                        {t("tunnels:targets.metadata")}
                                    </Badge>
                                )}
                            </div>
                            {canChange && (
                                <Button
                                    size="sm"
                                    variant="ghost"
                                    aria-label={t("tunnels:targets.removeNamed", { target })}
                                    onClick={() => setRemoving(target)}
                                >
                                    {t("tunnels:targets.remove")}
                                </Button>
                            )}
                        </li>
                    ))}
                </ul>
            </div>
            <ConfirmDialog
                open={removing !== null}
                onOpenChange={(open) => !open && setRemoving(null)}
                title={t("tunnels:targets.removeTitle", { target: removing ?? "" })}
                description={t("tunnels:targets.removeText")}
                confirmLabel={t("tunnels:targets.remove")}
                destructive
                onConfirm={remove}
            />
        </Card>
    );
}

// AddTarget saves an entry at once. The server says what is wrong with it.
function AddTarget({ policy, save }: Pick<CardProps, "policy" | "save">) {
    const t = useT();
    const [text, setText] = useState("");
    const [error, setError] = useState("");
    const [saving, setSaving] = useState(false);
    const target = text.trim();

    async function add(e: FormEvent) {
        e.preventDefault();
        if (names(policy).includes(target)) {
            setError(t("tunnels:targets.duplicate", { target }));
            return;
        }
        setSaving(true);
        setError("");
        try {
            const next = await save(policy.enabled, [...names(policy), target]);
            setText("");
            if (next.targets.at(-1)?.metadata) toast.warning(t("tunnels:targets.addedMetadata", { target }));
            else toast.success(t("tunnels:targets.added", { target }));
        } catch (err) {
            setError(humanizeError(err));
        } finally {
            setSaving(false);
        }
    }

    return (
        <form className="grid gap-3" onSubmit={(e) => void add(e)}>
            <Field label={t("tunnels:targets.label")} hint={t("tunnels:targets.hint")} error={error}>
                <Input
                    className="font-mono text-xs"
                    value={text}
                    placeholder="10.0.3.0/24:443"
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(e) => {
                        setText(e.target.value);
                        setError("");
                    }}
                />
            </Field>
            <Button type="submit" size="sm" className="w-fit" loading={saving} disabled={!target}>
                {t("tunnels:targets.add")}
            </Button>
        </form>
    );
}
