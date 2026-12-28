import { useMemo, useState } from "react";

import { useOnValueChange } from "@/lib/useOnValueChange";

import { Alert } from "@/components/ui/alert";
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
    withoutFamily,
} from "@/lib/capabilities";
import type { PluginBundleInfo } from "@/lib/api/agents/plugins";
import { pluginCommand } from "@/lib/pluginCommand";
import { pluginAbout, pluginName } from "@/lib/pluginName";
import { severityTone } from "@/lib/severity";
import ChoiceCard from "@/components/ChoiceCard";
import StateView from "@/components/StateView";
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
    /** As the plugin calls itself; the title has the name in the language of the page. */
    pluginName: string;
    description?: string;
    translations?: PluginBundleInfo["translations"];
    // Undefined until it is read: nothing can be approved unseen.
    declared: DeclaredCapability[] | undefined;
    // Its settings that can have secrets of the project.
    secretFields?: readonly string[];
    // Why it could not be read.
    error?: unknown;
    onRetry?: () => unknown;
    // Of a plugin that comes with the server: the families that are ticked at first.
    ticked?: readonly string[];
    // The host has the plugin already, and this changes what it may do.
    installed?: boolean;
    // Called with the operator-approved subset (family-name list)
    // when the operator clicks Install. Cancel doesn't fire this.
    onApprove: (granted: string[]) => Promise<void> | void;
}

const NOTHING: DeclaredCapability[] = [];

// CapabilityConfirmDialog asks what a plugin may do before it is installed. Each family has
// a box, with every path, command and host under it; a collection ticks several. Of a plugin
// by others nothing is ticked at first, so it gets only what somebody chose. The agent
// enforces the entries.
export default function CapabilityConfirmDialog({
    open,
    onOpenChange,
    pluginID,
    pluginVersion,
    pluginName: ownName,
    description,
    translations,
    declared: read,
    secretFields,
    error,
    onRetry,
    ticked,
    installed: atOpening = false,
    onApprove,
}: CapabilityConfirmDialogProps) {
    const t = useT();
    const name = pluginName({ id: pluginID, name: ownName, translations });
    const declared = read ?? NOTHING;
    // Ticked families. A Set for O(1) toggle, reset whenever the
    // dialog's subject changes — re-using state across opens would
    // surprise an operator who expected each install confirmation to
    // be independent.
    const [granted, setGranted] = useState<Set<string>>(() => new Set(ticked));
    // It is installed before the dialog is gone, and would change its title.
    const [installed] = useState(atOpening);
    const [submitting, setSubmitting] = useState(false);

    // Reset for another plugin too, not only when the dialog opens.
    useOnValueChange(`${open}:${pluginID}:${pluginVersion}`, () => {
        if (!open) return;
        setGranted(new Set(ticked));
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
                            k={installed ? "plugins:grant.change" : "plugins:grant.title"}
                            parts={{
                                name: <>{name}</>,
                                version: (
                                    <span className="font-mono text-xs text-muted-foreground">
                                        v{pluginVersion}
                                    </span>
                                ),
                            }}
                        />
                    </DialogTitle>
                    <DialogDescription>
                        {t(ticked ? "plugins:grant.included" : "plugins:grant.description")}
                    </DialogDescription>
                </DialogHeader>

                <Subject id={pluginID} ownName={name === ownName ? "" : ownName} about={pluginAbout({ id: pluginID, description, translations })} />

                {!read ? (
                    <StateView state="loading" what={t("plugins:grant.what")} error={error} onRetry={onRetry} />
                ) : sorted.length === 0 ? (
                    <p className="text-sm text-muted-foreground italic px-2 py-3">
                        {t("plugins:grant.noneDeclared")}
                    </p>
                ) : (
                    <ScrollArea className="max-h-[55vh] pr-2">
                        <div className="flex flex-col gap-3 py-2">
                            {/* Always open and first: whoever approves has to see every command. */}
                            <ul aria-label={t("plugins:grant.asksFor")} className="flex flex-col gap-2">
                                {sorted.map((cap) => (
                                    <CapabilityRow
                                        key={cap.family}
                                        cap={cap}
                                        checked={granted.has(cap.family)}
                                        missing={!!ticked && !granted.has(cap.family)}
                                        onToggle={() => toggle(cap.family)}
                                    />
                                ))}
                            </ul>
                            {!ticked && (
                                <>
                                    <div className="text-sm font-medium">{t("plugins:grant.orCollection")}</div>
                                    <CollectionsGrid
                                        declaredSet={declaredSet}
                                        activeID={activeCollection?.id ?? null}
                                        onPick={selectCollection}
                                        onClear={clearAll}
                                    />
                                </>
                            )}
                        </div>
                    </ScrollArea>
                )}

                <SecretsNote fields={secretFields} />
                <Separator />
                <div className="text-xs text-muted-foreground px-1">
                    {t("plugins:grant.granted", { n: granted.size, of: sorted.length })}
                    {!ticked && activeCollection && (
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
                        disabled={!read}
                        loading={submitting}
                    >
                        {t(installed ? "common:actions.save" : "common:actions.install")}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}

// Subject says which plugin it is. A translated name must not pass for another plugin, so
// its own stands beside the id. What it says of itself is never cut: the end may matter.
function Subject({ id, ownName, about }: { id: string; ownName: string; about: string }) {
    return (
        <div className="grid gap-2 px-1">
            <div className="text-xs wrap-anywhere text-muted-foreground">
                {ownName && <>{ownName} · </>}
                <span className="font-mono">{id}</span>
            </div>
            {about && <p className="max-h-48 overflow-y-auto text-sm wrap-anywhere whitespace-pre-line">{about.trim()}</p>}
        </div>
    );
}

// SecretsNote says what a plugin that can be given secrets could do with them.
function SecretsNote({ fields }: { fields?: readonly string[] }) {
    const t = useT();
    if (!fields?.length) return null;
    return (
        <Alert tone="warning" title={t("plugins:grant.secrets")}>
            {t("plugins:grant.secretsWhy")}
        </Alert>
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
    missing,
    onToggle,
}: {
    cap: DeclaredCapability;
    checked: boolean;
    // Say what does not work without it.
    missing: boolean;
    onToggle: () => void;
}) {
    const t = useT();
    const meta = capabilityMeta(cap.family);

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
                {missing && <p className="text-xs text-warning">{withoutFamily(cap.family)}</p>}
                <ScopeLines cap={cap} />
            </div>
        </li>
    );
}

// ScopeLines is every path, command and host that a capability reaches.
export function ScopeLines({ cap }: { cap: DeclaredCapability }) {
    const t = useT();
    const lines = scopeFor(cap);
    if (lines.length === 0) return null;
    const patterns = cap.paths?.some((path) => path !== "*" && /[*?]/.test(path));
    return (
        <>
            <ul className="mt-1 flex flex-col gap-1.5">
                {lines.map((line, i) => (
                    <li key={i} className="font-mono text-xs wrap-anywhere whitespace-pre-wrap text-foreground/80">
                        {line === "*" ? t("plugins:grant.anything") : line}
                    </li>
                ))}
            </ul>
            {patterns && (
                <p className="mt-1 text-xs text-muted-foreground">
                    <Trans k="plugins:grant.patterns" parts={{ code: <code className="font-mono" /> }} />
                </p>
            )}
        </>
    );
}

function scopeFor(cap: DeclaredCapability): string[] {
    if (cap.paths && cap.paths.length > 0) return cap.paths;
    if (cap.commands && cap.commands.length > 0) return cap.commands.map(pluginCommand);
    if (cap.hosts && cap.hosts.length > 0) return cap.hosts;
    return [];
}
