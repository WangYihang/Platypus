import { useState } from "react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import SettingRow from "@/components/SettingRow";
import { Switch } from "@/components/ui/switch";
import { humanizeError } from "@/lib/humanizeError";

interface Props {
    id: string;
    label: string;
    what: string;
    checked: boolean;
    canChange: boolean;
    // Said once it is saved.
    on: string;
    off: string;
    // Asked before it is turned off.
    confirm?: { title: string; text: string; button: string };
    onChange: (on: boolean) => Promise<unknown>;
}

// FeatureSwitch is a switch of a project that saves at once.
export default function FeatureSwitch({ id, label, what, checked, canChange, on, off, confirm, onChange }: Props) {
    const [saving, setSaving] = useState(false);
    const [turningOff, setTurningOff] = useState(false);

    async function change(to: boolean) {
        await onChange(to);
        toast.success(to ? on : off);
    }
    async function changeNow(to: boolean) {
        setSaving(true);
        try {
            await change(to);
        } catch (e) {
            toast.error(humanizeError(e));
        } finally {
            setSaving(false);
        }
    }
    return (
        <>
            <SettingRow label={label} description={what} htmlFor={id}>
                <Switch
                    id={id}
                    checked={checked}
                    disabled={!canChange || saving}
                    onCheckedChange={(to) => (to || !confirm ? void changeNow(to) : setTurningOff(true))}
                />
            </SettingRow>
            {confirm && (
                <ConfirmDialog
                    open={turningOff}
                    onOpenChange={setTurningOff}
                    title={confirm.title}
                    description={confirm.text}
                    confirmLabel={confirm.button}
                    destructive
                    onConfirm={() => change(false)}
                />
            )}
        </>
    );
}
