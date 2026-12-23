import { UseFormReturn } from "react-hook-form";

import {
    FormDescription,
    FormItem,
    FormLabel,
    FormMessage,
} from "@/components/ui/form";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

import {
    ARCH_ORDER,
    OS_ORDER,
    PlatformsState,
    archLabel,
    osLabel,
    preferredOrder,
} from "./platforms";
import { InstallFormValues } from "./schemas";
import { type T, useT } from "@/i18n";

interface Props {
    form: UseFormReturn<InstallFormValues>;
    platforms: PlatformsState;
}

// The platform of an install command: a system, then its processors. Nothing chosen means
// that the script finds out. It is a ToggleGroup because a Select cannot be empty. The
// wizard has a step for each instead.
export default function PlatformPickerField({ form, platforms }: Props) {
    const t = useT();
    const targetOS = form.watch("target_os") ?? "";
    const targetArch = form.watch("target_arch") ?? "";

    // Index live platforms by OS so the arch row only shows architectures
    // that actually have a published binary on the selected OS.
    const archsByOS = new Map<string, string[]>();
    if (platforms.status === "ready") {
        const tmp = new Map<string, Set<string>>();
        for (const p of platforms.platforms) {
            if (!tmp.has(p.os)) tmp.set(p.os, new Set());
            tmp.get(p.os)!.add(p.arch);
        }
        for (const [os, set] of tmp) {
            archsByOS.set(os, [...set].sort(preferredOrder(ARCH_ORDER)));
        }
    }
    const osList = [...archsByOS.keys()].sort(preferredOrder(OS_ORDER));
    const archList = targetOS ? (archsByOS.get(targetOS) ?? []) : [];

    function pickOS(next: string) {
        // Radix emits "" when the user deselects the active item by
        // clicking it again — let that propagate as "back to
        // auto-detect" rather than an "OS but no arch" half state.
        form.setValue("target_os", next);
        // Switching OS invalidates whatever arch was picked — even if
        // the new OS happens to have the same arch name, forcing a
        // re-pick keeps the cascade honest.
        form.setValue("target_arch", "");
    }

    function pickArch(next: string) {
        form.setValue("target_arch", next);
    }

    const description = describePlatformsState(t, platforms, targetOS, targetArch);

    return (
        <FormItem>
            <FormLabel>{t("enrollment:platform.label")}</FormLabel>
            <div className="space-y-3">
                <ToggleGroup
                    type="single"
                    variant="outline"
                    size="sm"
                    value={targetOS}
                    onValueChange={pickOS}
                    disabled={platforms.status !== "ready"}
                    className="flex-wrap justify-start"
                >
                    {osList.map((os) => (
                        <ToggleGroupItem key={os} value={os}>
                            {osLabel(os)}
                        </ToggleGroupItem>
                    ))}
                </ToggleGroup>
                {targetOS && archList.length > 0 && (
                    <ToggleGroup
                        type="single"
                        variant="outline"
                        size="sm"
                        value={targetArch}
                        onValueChange={pickArch}
                        className="flex-wrap justify-start"
                    >
                        {archList.map((arch) => (
                            <ToggleGroupItem key={arch} value={arch}>
                                {archLabel(arch)}
                            </ToggleGroupItem>
                        ))}
                    </ToggleGroup>
                )}
            </div>
            <FormDescription>{description}</FormDescription>
            <FormMessage />
        </FormItem>
    );
}

function describePlatformsState(
    t: T,
    platforms: PlatformsState,
    targetOS: string,
    targetArch: string,
): string {
    if (platforms.status === "loading") return t("enrollment:platform.loading");
    if (platforms.status === "empty") {
        return t("enrollment:platform.emptyHowTo", { channel: platforms.channel });
    }
    if (platforms.status === "error") {
        return t("enrollment:platform.failed", { error: platforms.message });
    }
    if (targetOS && targetArch) return t("enrollment:platform.pinned", { platform: `${targetOS}/${targetArch}` });
    if (targetOS) {
        return t("enrollment:platform.pickArch");
    }
    return t("enrollment:platform.pickBoth");
}
