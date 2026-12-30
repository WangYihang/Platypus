import { Suspense, useId } from "react";

import { lazyPart, withoutSpinner } from "@/components/lazyPart";
import { Switch } from "@/components/ui/switch";
import { useT, withTexts } from "@/i18n";

const LookOnlyRules = withoutSpinner(lazyPart(withTexts(() => import("@/pages/host/lookonly/LookOnlyRules"), "lookOnly")));

interface Props {
    /** What the new host runs. */
    os?: string;
    checked: boolean;
    onChange: (on: boolean) => void;
}

// LookOnlySwitch installs the host so that it only lets itself be looked at (#710), and says what that means.
export default function LookOnlySwitch({ os, checked, onChange }: Props) {
    const t = useT();
    const id = useId();
    return (
        <div className="grid gap-3 rounded-md border border-border px-4 py-3">
            <div className="flex items-start gap-3">
                <Switch id={id} aria-describedby={`${id}-what`} className="mt-0.5" checked={checked} onCheckedChange={onChange} data-testid="look-only-switch" />
                <div className="min-w-0">
                    <label htmlFor={id} className="cursor-pointer text-sm font-medium text-text-primary">
                        {t("enrollment:lookOnly.label")}
                    </label>
                    <p id={`${id}-what`} className="text-sm text-text-secondary">
                        {t(os === "windows" ? "enrollment:lookOnly.whatWindows" : "enrollment:lookOnly.what")}
                    </p>
                </div>
            </div>
            {checked && (
                <Suspense fallback={null}>
                    <LookOnlyRules os={os} />
                </Suspense>
            )}
        </div>
    );
}
