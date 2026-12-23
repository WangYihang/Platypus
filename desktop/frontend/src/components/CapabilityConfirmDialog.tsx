import { useMemo, useState } from "react";

import { useOnValueChange } from "@/lib/useOnValueChange";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Separator } from "@/components/ui/separator";

import {
    CAPABILITY_COLLECTIONS,
    CapabilityCollection,
    capabilityMeta,
    matchingCollection,
    sortCapabilities,
} from "@/lib/capabilities";
import { severityTone } from "@/lib/severity";
import ChoiceCard from "@/components/ChoiceCard";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

// Declared capability shape — what the plugin's manifest asks for.
// The `family` is the agent-side capability id ("fs.read", "exec",
// …); the optional fields are the manifest's upper-bound scope. We
// only show these as informational text — the agent's host fns
// enforce them.
export interface DeclaredCapability {
    family: string;
    paths?: string[];
    commands?: string[];
    hosts?: string[];
}

export interface CapabilityConfirmDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    pluginID: string;
    pluginVersion: string;
    pluginName: string;
    declared: DeclaredCapability[];
    // Called with the operator-approved subset (family-name list)
    // when the operator clicks Install. Cancel doesn't fire this.
    onApprove: (granted: string[]) => Promise<void> | void;
}

// CapabilityConfirmDialog gates every plugin install behind an
// explicit capability approval. Two layers, both opt-in:
//
//   1. COLLECTIONS — preset bundles ("Read-only inspection", "File
//      management", "Process control", "Network access", "Full
//      access"). Operators usually pick a collection that matches
//      the plugin's purpose and stop there.
//
//   2. ADVANCED — per-capability checkboxes for operators who want
//      to grant a custom subset. Selecting a collection pre-fills
//      these; ticking individual ones clears the collection
//      highlight (we recompute matchingCollection on every toggle).
//
// Default state is "no collection picked, no boxes ticked" — the
// secure-by-default posture: pressing Install with nothing chosen
// yields a permission-less plugin that fails on its first host_*
// call. Path / command / host scope strings come straight from the
// manifest and surface beneath the per-family rows; they're
// informational because the agent's host fns enforce them.
export default function CapabilityConfirmDialog({
    open,
    onOpenChange,
    pluginID,
    pluginVersion,
    pluginName,
    declared,
    onApprove,
}: CapabilityConfirmDialogProps) {
    const t = useT();
    // Ticked families. A Set for O(1) toggle, reset whenever the
    // dialog's subject changes — re-using state across opens would
    // surprise an operator who expected each install confirmation to
    // be independent.
    const [granted, setGranted] = useState<Set<string>>(() => new Set());
    const [submitting, setSubmitting] = useState(false);
    const [advancedOpen, setAdvancedOpen] = useState(false);

    // pluginID / pluginVersion are triggers, not values the body
    // reads: the form must reset when the dialog is pointed at a
    // different plugin, not only when it opens. That is what the rule
    // reads as an extra dependency.
    // Keyed on the dialog's subject, not just `open`: pluginID and
    // pluginVersion were in the dependency array for exactly that
    // reason, and needed a suppression because the body read neither.
    // Naming the tuple says it directly.
    useOnValueChange(`${open}:${pluginID}:${pluginVersion}`, () => {
        if (!open) return;
        setGranted(new Set());
        setAdvancedOpen(false);
        setSubmitting(false);
    });

    const sorted = useMemo(() => sortCapabilities(declared), [declared]);
    const declaredSet = useMemo(
        () => new Set(declared.map((d) => d.family)),
        [declared],
    );
    // Compute which collection (if any) the current grant set matches.
    // Drives the visual "selected" pill on the collection cards so an
    // operator who tweaked individual boxes can still see they're on
    // a recognised preset (or fell off into Custom territory).
    const activeCollection = useMemo(
        () => matchingCollection(declaredSet, granted),
        [declaredSet, granted],
    );

    function toggle(family: string) {
        setGranted((prev) => {
            const next = new Set(prev);
            if (next.has(family)) next.delete(family);
            else next.add(family);
            return next;
        });
    }

    function selectCollection(c: CapabilityCollection) {
        // Pre-fill with the collection's families, restricted to what
        // the plugin actually declared — granting a family the plugin
        // never asked for is meaningless and would confuse the
        // matchingCollection check on the next render.
        const next = new Set<string>();
        for (const f of c.families) {
            if (declaredSet.has(f)) next.add(f);
        }
        setGranted(next);
    }

    function clearAll() {
        setGranted(new Set());
    }

    async function handleSubmit() {
        if (submitting) return;
        setSubmitting(true);
        try {
            await onApprove(Array.from(granted));
        } finally {
            setSubmitting(false);
        }
    }

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-xl">
                <DialogHeader>
                    <DialogTitle>
                        <Trans
                            k="plugins:grant.title"
                            parts={{
                                name: <>{pluginName}</>,
                                version: (
                                    <span className="font-mono text-xs text-muted-foreground">
                                        v{pluginVersion}
                                    </span>
                                ),
                            }}
                        />
                    </DialogTitle>
                    <DialogDescription>
                        {t("plugins:grant.description")}
                    </DialogDescription>
                </DialogHeader>

                <div className="px-1 text-xs font-mono text-muted-foreground">
                    {pluginID}
                </div>

                {sorted.length === 0 ? (
                    <p className="text-sm text-muted-foreground italic px-2 py-3">
                        {t("plugins:grant.noneDeclared")}
                    </p>
                ) : (
                    <ScrollArea className="max-h-[55vh] pr-2">
                        <div className="flex flex-col gap-3 py-2">
                            <CollectionsGrid
                                declaredSet={declaredSet}
                                activeID={activeCollection?.id ?? null}
                                onPick={selectCollection}
                                onClear={clearAll}
                            />

                            <Button
                                type="button"
                                variant="link"
                                size="sm"
                                className="self-start px-0"
                                aria-expanded={advancedOpen}
                                onClick={() => setAdvancedOpen((o) => !o)}
                            >
                                {advancedOpen ? t("plugins:grant.hideAdvanced") : t("plugins:grant.showAdvanced")}
                            </Button>

                            {advancedOpen && (
                                <ul
                                    aria-label={t("plugins:grant.advanced")}
                                    className="flex flex-col gap-2"
                                >
                                    {sorted.map((cap) => (
                                        <CapabilityRow
                                            key={cap.family}
                                            cap={cap}
                                            checked={granted.has(cap.family)}
                                            onToggle={() => toggle(cap.family)}
                                        />
                                    ))}
                                </ul>
                            )}
                        </div>
                    </ScrollArea>
                )}

                <Separator />
                <div className="text-xs text-muted-foreground px-1">
                    {t("plugins:grant.granted", { n: granted.size, of: sorted.length })}
                    {activeCollection && (
                        <span>{t("plugins:grant.matches", { collection: activeCollection.label })}</span>
                    )}
                </div>

                <DialogFooter>
                    <Button
                        variant="outline"
                        type="button"
                        onClick={() => onOpenChange(false)}
                    >
                        {t("common:actions.cancel")}
                    </Button>
                    <Button
                        type="button"
                        onClick={handleSubmit}
                        loading={submitting}
                    >
                        {t("common:actions.install")}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

// CollectionsGrid is the row of "preset" cards above the per-cap
// list. Each card shows what it grants in plain English; clicking
// it pre-fills the operator's grant set. A separate "Clear" card
// (rendered last) lets the operator drop back to nothing without
// hunting for the toggle.
function CollectionsGrid({
    declaredSet,
    activeID,
    onPick,
    onClear,
}: {
    declaredSet: Set<string>;
    activeID: string | null;
    onPick: (c: CapabilityCollection) => void;
    onClear: () => void;
}) {
    const t = useT();
    return (
        <div
            role="group"
            aria-label={t("plugins:grant.collections")}
            className="grid grid-cols-1 sm:grid-cols-2 gap-2"
        >
            {CAPABILITY_COLLECTIONS.map((c) => {
                const declaredCount = c.families.filter((f) => declaredSet.has(f)).length;
                const totalCount = c.families.length;
                return (
                    <ChoiceCard
                        key={c.id}
                        title={c.label}
                        badge={<Badge tone={severityTone(c.risk)}>{t(`plugins:risk.${c.risk}`)}</Badge>}
                        selected={activeID === c.id}
                        disabled={declaredCount === 0}
                        onClick={() => onPick(c)}
                    >
                        <span>{c.summary}</span>
                        <span className="text-text-muted">
                            {t("plugins:grant.grants", { n: declaredCount, of: totalCount })}
                        </span>
                    </ChoiceCard>
                );
            })}
            <ChoiceCard title={t("plugins:grant.custom")} onClick={onClear}>
                {t("plugins:grant.customNote")}
            </ChoiceCard>
        </div>
    );
}

function CapabilityRow({
    cap,
    checked,
    onToggle,
}: {
    cap: DeclaredCapability;
    checked: boolean;
    onToggle: () => void;
}) {
    const t = useT();
    const meta = capabilityMeta(cap.family);
    const scopeLines = scopeFor(cap);

    return (
        <li className="flex gap-3 rounded-md border border-border p-3">
            <Checkbox
                aria-label={meta.label}
                checked={checked}
                onCheckedChange={onToggle}
                className="mt-1"
            />
            <div className="flex flex-col gap-1 flex-1 min-w-0">
                <div className="flex items-center gap-2">
                    <span className="text-sm font-medium">{meta.label}</span>
                    <Badge tone={severityTone(meta.risk)}>{t(`plugins:risk.${meta.risk}`)}</Badge>
                    <span className="text-xs font-mono text-muted-foreground">
                        {cap.family}
                    </span>
                </div>
                <p className="text-xs text-muted-foreground">{meta.summary}</p>
                {scopeLines.length > 0 && (
                    <ul className="flex flex-col gap-0.5 mt-1">
                        {scopeLines.map((line, i) => (
                            <li
                                key={i}
                                className="text-xs font-mono text-foreground/80 break-all"
                            >
                                {line}
                            </li>
                        ))}
                    </ul>
                )}
            </div>
        </li>
    );
}

function scopeFor(cap: DeclaredCapability): string[] {
    if (cap.paths && cap.paths.length > 0) return cap.paths;
    if (cap.commands && cap.commands.length > 0) return cap.commands;
    if (cap.hosts && cap.hosts.length > 0) return cap.hosts;
    return [];
}
