import { Suspense, useEffect, useMemo, useState } from "react";

import { useResetOnOpen } from "@/lib/useOnValueChange";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import { hostHref } from "../../../layout/nav";
import { useCurrentProject } from "../../../layout/ProjectShell";
import {
    EnrollmentPreset,
    IssueInstallResponse,
    PluginSpecRef,
    getServerInfo,
    issueInstallArtifact,
    listEnrollmentPresets,
    seedEnrollmentPresets,
} from "../../../lib/api";
import { lazyPart } from "../../../components/lazyPart";
import StateView from "../../../components/StateView";
import { PluginSpecDraft } from "../../../components/PluginSpecEditor";
import { humanizeError } from "../../../lib/humanizeError";
import { duration } from "../../../lib/time";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";

import {
    ARCH_ORDER,
    OS_ORDER,
    archLabel,
    osLabel,
    preferredOrder,
    useInstallPlatforms,
} from "../../enrollment/platforms";
import StepIndicator from "./StepIndicator";
import WizardFooter from "./WizardFooter";
import OSStep from "./steps/OSStep";
import PickPresetStep, { PresetsState } from "./steps/PickPresetStep";
import ArchStep from "./steps/ArchStep";
import ServerEndpointStep from "./steps/ServerEndpointStep";
import DownloadTLSStep from "./steps/DownloadTLSStep";
import TTLStep from "./steps/TTLStep";
import PATMaxUsesStep from "./steps/PATMaxUsesStep";
import AutoApproveStep from "./steps/AutoApproveStep";
import BaselinePluginsStep from "./steps/BaselinePluginsStep";
import DescriptionStep from "./steps/DescriptionStep";
import ReviewStep from "./steps/ReviewStep";
import RunStep from "./steps/RunStep";
import { STEPS, Step } from "./steps";
import { useArrivals } from "./useArrivals";
import { useEnrollWizardOpen } from "./useEnrollWizardOpen";
import { type T, useT, withTexts } from "@/i18n";

const ArrivedStep = lazyPart(withTexts(() => import("./steps/ArrivedStep"), "host", "hosts", "plugins", "prepare"));

type InstallPlatformsState = ReturnType<typeof useInstallPlatforms>;

type ReviewSummaryRow = {
    label: string;
    value: string;
    editStep: Step;
};

type PresetFields = {
    serverEndpoint: string;
    targetOS: string;
    targetArch: string;
    ttlSeconds: number | undefined;
    installMaxUses: number | undefined;
    patMaxUses: number | undefined;
    autoApprove: boolean;
    skipTLSVerification: boolean;
    pluginSpecs: PluginSpecDraft[];
    description: string;
};

function buildArchsByOS(platforms: InstallPlatformsState): Map<string, string[]> {
    const map = new Map<string, string[]>();
    if (platforms.status !== "ready") return map;
    const tmp = new Map<string, Set<string>>();
    for (const p of platforms.platforms) {
        let set = tmp.get(p.os);
        if (!set) {
            set = new Set<string>();
            tmp.set(p.os, set);
        }
        set.add(p.arch);
    }
    for (const [os, set] of tmp) {
        map.set(os, [...set].sort(preferredOrder(ARCH_ORDER)));
    }
    return map;
}

function presetFields(p: EnrollmentPreset, liveServerEndpoint: string): PresetFields {
    return {
        serverEndpoint: p.server_endpoint || liveServerEndpoint || "",
        targetOS: p.target_os || "",
        targetArch: p.target_arch || "",
        ttlSeconds: p.ttl_seconds,
        installMaxUses: p.max_uses,
        patMaxUses: p.pat_max_uses,
        autoApprove: p.auto_approve,
        skipTLSVerification: p.skip_tls_verification,
        pluginSpecs: (p.plugin_specs ?? []) as PluginSpecDraft[],
        description: p.pat_description ?? "",
    };
}

function canAdvanceStep(
    step: Step,
    serverEndpoint: string,
    patMaxUses: number | undefined,
    ttlSeconds: number | undefined,
    installMaxUses: number | undefined,
): boolean {
    if (step === "server") return !!serverEndpoint.trim();
    if (step === "pat_max_uses") {
        return (
            patMaxUses === undefined ||
            (Number.isFinite(patMaxUses) && patMaxUses > 0)
        );
    }
    if (step !== "ttl") return true;
    const ttlOk =
        ttlSeconds === undefined ||
        (Number.isFinite(ttlSeconds) && ttlSeconds > 0);
    const usesOk =
        installMaxUses === undefined ||
        (Number.isFinite(installMaxUses) && installMaxUses > 0);
    return ttlOk && usesOk;
}

function buildReviewSummary(t: T, input: {
    serverEndpoint: string;
    skipTLSVerification: boolean;
    targetOS: string;
    targetArch: string;
    ttlSeconds?: number;
    installMaxUses?: number;
    patMaxUses?: number;
    autoApprove: boolean;
    pluginSpecs: PluginSpecDraft[];
    description: string;
}): ReviewSummaryRow[] {
    return [
        {
            label: t("enrollment:review.server"),
            value: input.serverEndpoint.trim() || t("enrollment:review.required"),
            editStep: "server",
        },
        {
            label: t("enrollment:review.tls"),
            value: input.skipTLSVerification
                ? t("enrollment:review.tlsSkip")
                : t("enrollment:review.tlsStrict"),
            editStep: "download_tls",
        },
        {
            label: t("enrollment:review.os"),
            value: input.targetOS ? osLabel(input.targetOS) : t("enrollment:review.auto"),
            editStep: "os",
        },
        {
            label: t("enrollment:review.arch"),
            value: input.targetArch ? archLabel(input.targetArch) : t("enrollment:review.auto"),
            editStep: "arch",
        },
        {
            label: t("enrollment:review.ttl"),
            value: input.ttlSeconds ? duration("s", input.ttlSeconds) : t("enrollment:review.default", { value: duration("s", 300) }),
            editStep: "ttl",
        },
        {
            label: t("enrollment:review.uses"),
            value: input.installMaxUses ? String(input.installMaxUses) : t("enrollment:review.default", { value: 1 }),
            editStep: "ttl",
        },
        {
            label: t("enrollment:review.tokenUses"),
            value: input.patMaxUses ? String(input.patMaxUses) : t("enrollment:review.default", { value: 1 }),
            editStep: "pat_max_uses",
        },
        {
            label: t("enrollment:review.approval"),
            value: input.autoApprove ? t("enrollment:review.autoApprove") : t("enrollment:review.manual"),
            editStep: "auto_approve",
        },
        {
            label: t("enrollment:review.plugins"),
            value:
                input.pluginSpecs.length === 0
                    ? t("enrollment:review.noPlugins")
                    : t("enrollment:review.pluginList", { n: input.pluginSpecs.length, plugins: input.pluginSpecs.map((s) => s.plugin_id).join(", ") }),
            editStep: "baseline_plugins",
        },
        {
            label: t("enrollment:form.note"),
            value: input.description.trim() || t("enrollment:review.noNote"),
            editStep: "description",
        },
    ];
}

function removePreset(state: PresetsState, id: string): PresetsState {
    if (state.status !== "ready") return state;
    return {
        status: "ready",
        presets: state.presets.filter((p) => p.preset_id !== id),
    };
}

function handlePresetSaved(
    id: string,
    projectID: string,
    setEditingPresetID: (id: string | null) => void,
    setPresets: (state: PresetsState) => void,
) {
    setEditingPresetID(id);
    // Refresh the cached list so the next time the operator hits Back
    // on the picker they see the just-saved row.
    listEnrollmentPresets(projectID)
        .then((rows) => setPresets({ status: "ready", presets: rows }))
        .catch(() => {
            /* leave stale; list refreshes on next open */
        });
}

function loadWizardInitialData(
    open: boolean,
    projectID: string,
    onEndpoint: (endpoint: string) => void,
    onLiveEndpoint: (endpoint: string) => void,
    setPresets: (state: PresetsState) => void,
) {
    if (!open) return;
    // Best-effort prefill. Failures fall through to a blank input —
    // the operator just types it in step 3.
    getServerInfo()
        .then((info) => {
            if (info.public_addr) {
                onEndpoint(info.public_addr);
                onLiveEndpoint(info.public_addr);
            }
        })
        .catch(() => {
            /* leave blank */
        });

    // Synchronising with a fetch that also seeds server-side defaults on first open. The
    // write makes it a mutation, not a query.
    setPresets({ status: "loading" });
    listEnrollmentPresets(projectID)
        .then(async (rows) => {
            // First open of a fresh project: the list comes back
            // empty, so seed three system defaults from the live
            // install manifest. Idempotent on the server (INSERT
            // OR IGNORE keyed on (project_id, name)) so this stays
            // safe even if a second client races us.
            if (rows.length === 0) {
                try {
                    const seeded = await seedEnrollmentPresets(projectID);
                    setPresets({ status: "ready", presets: seeded });
                    return;
                } catch {
                    // Seeding is opportunistic. If the BE refuses
                    // (no manifest, distributor disabled, …) we
                    // still want the picker to render its empty
                    // state instead of blocking on the seed step.
                    setPresets({ status: "ready", presets: [] });
                    return;
                }
            }
            setPresets({ status: "ready", presets: rows });
        })
        .catch((e) => {
            setPresets({ status: "error", message: humanizeError(e) });
        });
}

interface WizardStepViewProps {
    step: Step;
    projectID: string;
    presets: PresetsState;
    platforms: InstallPlatformsState;
    osList: string[];
    archList: string[];
    targetOS: string;
    targetArch: string;
    serverEndpoint: string;
    skipTLSVerification: boolean;
    ttlSeconds: number | undefined;
    installMaxUses: number | undefined;
    patMaxUses: number | undefined;
    autoApprove: boolean;
    pluginSpecs: PluginSpecDraft[];
    description: string;
    liveServerEndpoint: string;
    issued: IssueInstallResponse | null;
    editingPresetID: string | null;
    reviewSummary: ReviewSummaryRow[];
    setStep: (step: Step) => void;
    setTargetOS: (v: string) => void;
    setTargetArch: (v: string) => void;
    setServerEndpoint: (v: string) => void;
    setSkipTLSVerification: (v: boolean) => void;
    setTtlSeconds: (v: number | undefined) => void;
    setInstallMaxUses: (v: number | undefined) => void;
    setPatMaxUses: (v: number | undefined) => void;
    setAutoApprove: (v: boolean) => void;
    setPluginSpecs: (v: PluginSpecDraft[]) => void;
    setDescription: (v: string) => void;
    setPresets: (state: PresetsState) => void;
    setEditingPresetID: (id: string | null) => void;
    onPickPreset: (p: EnrollmentPreset) => void;
    onEditPreset: (p: EnrollmentPreset) => void;
}

async function issueInstallCommand(args: {
    projectID: string;
    serverEndpoint: string;
    targetOS: string;
    targetArch: string;
    ttlSeconds: number | undefined;
    installMaxUses: number | undefined;
    patMaxUses: number | undefined;
    autoApprove: boolean;
    description: string;
    pluginSpecs: PluginSpecDraft[];
}): Promise<IssueInstallResponse> {
    return issueInstallArtifact(args.projectID, {
        server_endpoint: args.serverEndpoint.trim(),
        target_os: args.targetOS || undefined,
        target_arch: args.targetArch || undefined,
        ttl_seconds: args.ttlSeconds,
        max_uses: args.installMaxUses,
        pat_max_uses: args.patMaxUses,
        auto_approve: args.autoApprove,
        pat_description: args.description.trim() || undefined,
        plugin_specs:
            args.pluginSpecs.length > 0
                ? (args.pluginSpecs as PluginSpecRef[])
                : undefined,
    });
}

function nextWizardStep(
    step: Step,
    currentIdx: number,
    canNext: boolean,
    isLastBeforeRun: boolean,
): Step | null {
    if (!canNext || isLastBeforeRun) return null;
    // pick_preset doesn't have a Next — the picker carries its own
    // "Use" / "Start blank" affordances. Defensive guard so the
    // keyboard / external Next path can't silently advance past it.
    if (step === "pick_preset") return null;
    const next = STEPS[currentIdx + 1];
    if (next && next !== "run") return next;
    return null;
}

function previousWizardStep(currentIdx: number, isFirst: boolean): Step | null {
    if (isFirst) return null;
    const prev = STEPS[currentIdx - 1];
    return prev ?? null;
}

function onOSPicked(
    v: string,
    setTargetOS: (v: string) => void,
    setTargetArch: (v: string) => void,
    setStep: (step: Step) => void,
) {
    setTargetOS(v);
    // Switching OS invalidates the prior arch pick — the same arch name
    // on a different OS is still a re-pick, not a carry-over.
    setTargetArch("");
    // Auto-advance to the arch step on a confirmed pick. Empty `v`
    // means the operator deselected — stay put so they can re-pick.
    if (v) setStep("arch");
}

function WizardStepView(p: WizardStepViewProps) {
    switch (p.step) {
        case "pick_preset":
            return (
                <PickPresetStep
                    projectID={p.projectID}
                    state={p.presets}
                    liveServerEndpoint={p.liveServerEndpoint}
                    onPick={p.onPickPreset}
                    onStartBlank={() => {
                        p.setEditingPresetID(null);
                        p.setStep("server");
                    }}
                    onEdit={p.onEditPreset}
                    onDeleted={(id) =>
                        p.setPresets(removePreset(p.presets, id))
                    }
                />
            );
        case "server":
            return (
                <ServerEndpointStep
                    serverEndpoint={p.serverEndpoint}
                    onChange={p.setServerEndpoint}
                />
            );
        case "download_tls":
            return (
                <DownloadTLSStep
                    skipTLS={p.skipTLSVerification}
                    onSkipTLSChange={p.setSkipTLSVerification}
                />
            );
        case "os":
            return (
                <OSStep
                    platforms={p.platforms}
                    osList={p.osList}
                    value={p.targetOS}
                    onChange={(v) =>
                        onOSPicked(
                            v,
                            p.setTargetOS,
                            p.setTargetArch,
                            p.setStep,
                        )
                    }
                />
            );
        case "arch":
            return (
                <ArchStep
                    os={p.targetOS}
                    archList={p.archList}
                    value={p.targetArch}
                    onChange={p.setTargetArch}
                />
            );
        case "ttl":
            return (
                <TTLStep
                    ttlSeconds={p.ttlSeconds}
                    onChange={p.setTtlSeconds}
                    maxUses={p.installMaxUses}
                    onMaxUsesChange={p.setInstallMaxUses}
                />
            );
        case "pat_max_uses":
            return (
                <PATMaxUsesStep
                    patMaxUses={p.patMaxUses}
                    onChange={p.setPatMaxUses}
                />
            );
        case "auto_approve":
            return (
                <AutoApproveStep
                    autoApprove={p.autoApprove}
                    onChange={p.setAutoApprove}
                />
            );
        case "baseline_plugins":
            return (
                <BaselinePluginsStep
                    value={p.pluginSpecs}
                    onChange={p.setPluginSpecs}
                />
            );
        case "description":
            return (
                <DescriptionStep
                    description={p.description}
                    onChange={p.setDescription}
                />
            );
        case "review":
            return (
                <ReviewStep
                    summary={p.reviewSummary}
                    onEdit={p.setStep}
                    projectID={p.projectID}
                    editingPresetID={p.editingPresetID}
                    presetSnapshot={buildPresetSnapshot(p)}
                    onSaved={(id) =>
                        handlePresetSaved(
                            id,
                            p.projectID,
                            p.setEditingPresetID,
                            p.setPresets,
                        )
                    }
                />
            );
        case "run":
            return (
                <RunStepSlot
                    issued={p.issued}
                    skipTLSVerification={p.skipTLSVerification}
                />
            );
        default:
            return null;
    }
}

function buildPresetSnapshot(p: WizardStepViewProps) {
    // The wizard doesn't carry a "preset name" field; the operator
    // types one in the Save form. Pass an empty string here so the
    // form starts blank.
    return {
        name: "",
        description: undefined,
        server_endpoint: p.serverEndpoint.trim() || undefined,
        target_os: p.targetOS || undefined,
        target_arch: p.targetArch || undefined,
        ttl_seconds: p.ttlSeconds,
        max_uses: p.installMaxUses,
        pat_max_uses: p.patMaxUses,
        auto_approve: p.autoApprove,
        skip_tls_verification: p.skipTLSVerification,
        plugin_specs: p.pluginSpecs.length > 0 ? p.pluginSpecs : undefined,
        pat_description: p.description.trim() || undefined,
    };
}

function RunStepSlot({
    issued,
    skipTLSVerification,
}: {
    issued: IssueInstallResponse | null;
    skipTLSVerification: boolean;
}) {
    if (!issued) return null;
    return <RunStep result={issued} initialSkipTLS={skipTLSVerification} />;
}

export default function EnrollAgentWizard() {
    const t = useT();
    const project = useCurrentProject();
    const { open, setOpen } = useEnrollWizardOpen();
    const navigate = useNavigate();

    const [step, setStep] = useState<Step>("pick_preset");
    const arrivals = useArrivals(project.id, open && step === "run");
    const arrived = arrivals?.kind === "arrived" ? arrivals : undefined;
    const [skipTLSVerification, setSkipTLSVerification] = useState(true);
    const [targetOS, setTargetOS] = useState("");
    const [targetArch, setTargetArch] = useState("");
    const [serverEndpoint, setServerEndpoint] = useState("");
    const [liveServerEndpoint, setLiveServerEndpoint] = useState("");
    const [ttlSeconds, setTtlSeconds] = useState<number | undefined>(undefined);
    const [installMaxUses, setInstallMaxUses] = useState<number | undefined>(undefined);
    const [patMaxUses, setPatMaxUses] = useState<number | undefined>(undefined);
    const [autoApprove, setAutoApprove] = useState(false);
    // pluginSpecs is the rich operator-authored shape — plugin_id +
    // version + granted_capabilities + config_overrides +
    // schema_version per entry. Replaces the legacy []string of
    // plugin ids. The save-as-preset + issueInstallArtifact paths
    // each project to the right wire shape.
    const [pluginSpecs, setPluginSpecs] = useState<PluginSpecDraft[]>([]);
    const [description, setDescription] = useState("");
    const [submitting, setSubmitting] = useState(false);
    const [issued, setIssued] = useState<IssueInstallResponse | null>(null);
    const [presets, setPresets] = useState<PresetsState>({ status: "loading" });
    // Tracks which preset (if any) the operator is currently editing.
    // Set when the user clicks "Edit" on a preset card and used by the
    // Save-as-preset action on Review to PUT instead of POST.
    const [editingPresetID, setEditingPresetID] = useState<string | null>(
        null,
    );

    // Reset on every open transition. Remounting on close-then-open
    // would flash the platforms-loading skeleton each time, so we
    // keep the wizard mounted and snap state back instead.
    // Shared producer — see platforms.ts. This and IssueInstallDialog
    // each built the same four-case state by hand, and now share the
    // fetch too: opening one after the other reuses the manifest.
    const platforms = useInstallPlatforms(open);

    // Form state resets during render; the loads below stay in an
    // effect because they are what effects are for.
    const reset = () => {
        setStep("pick_preset");
        setTargetOS("");
        setTargetArch("");
        setTtlSeconds(undefined);
        setInstallMaxUses(undefined);
        setPatMaxUses(undefined);
        setAutoApprove(false);
        setPluginSpecs([]);
        setDescription("");
        setSkipTLSVerification(true);
        setIssued(null);
        setSubmitting(false);
        setEditingPresetID(null);
    };
    useResetOnOpen(open, reset);

    useEffect(() => {
        // The helper owns the loading/error branches so this effect
        // stays a single synchronous kick-off.
        loadWizardInitialData(
            open,
            project.id,
            setServerEndpoint,
            setLiveServerEndpoint,
            setPresets,
        );
    }, [open, project.id]);

    // Index the flat platform list by OS so step 2 can show only
    // architectures the active channel actually publishes for the OS
    // step 1 picked.
    const archsByOS = useMemo(() => buildArchsByOS(platforms), [platforms]);
    const osList = useMemo(
        () => [...archsByOS.keys()].sort(preferredOrder(OS_ORDER)),
        [archsByOS],
    );
    const archList = archsByOS.get(targetOS) ?? [];

    async function generateCommands() {
        if (!serverEndpoint.trim()) return;
        setSubmitting(true);
        try {
            const r = await issueInstallCommand({
                projectID: project.id,
                serverEndpoint,
                targetOS,
                targetArch,
                ttlSeconds,
                installMaxUses,
                patMaxUses,
                autoApprove,
                description,
                pluginSpecs,
            });
            setIssued(r);
            setStep("run");
        } catch (e) {
            toast.error(t("enrollment:wizard.failed", { error: humanizeError(e) }));
        } finally {
            setSubmitting(false);
        }
    }

    function finish() {
        if (arrived) {
            void navigate(hostHref(project.slug, arrived.first.id));
            return;
        }
        // Strip ?enroll AND set ?await=enroll in one history entry so
        // the existing wait banner picks up the new agent without the
        // URL flickering through an intermediate state.
        setOpen(false, { key: "await", value: "enroll" });
    }

    function snapToPreset(p: EnrollmentPreset) {
        const f = presetFields(p, liveServerEndpoint);
        setServerEndpoint(f.serverEndpoint);
        setTargetOS(f.targetOS);
        setTargetArch(f.targetArch);
        setTtlSeconds(f.ttlSeconds);
        setInstallMaxUses(f.installMaxUses);
        setPatMaxUses(f.patMaxUses);
        setAutoApprove(f.autoApprove);
        setSkipTLSVerification(f.skipTLSVerification);
        setPluginSpecs(f.pluginSpecs);
        setDescription(f.description);
    }

    // applyPreset snaps every wizard field to the preset's saved
    // values and jumps the operator straight to Review. Server
    // endpoint falls back to the live server when the preset doesn't
    // carry one (older presets, or a deliberate "use whatever the
    // server is right now" choice).
    function applyPreset(p: EnrollmentPreset) {
        snapToPreset(p);
        setEditingPresetID(null);
        setStep("review");
    }

    // editPreset prefills wizard state from a preset and starts the
    // operator at the Server step. The Review step's "Save as preset"
    // PUTs (rather than POSTs) while editingPresetID is non-null.
    function editPreset(p: EnrollmentPreset) {
        snapToPreset(p);
        setEditingPresetID(p.preset_id);
        setStep("server");
    }

    const currentIdx = STEPS.indexOf(step);
    const isFirst = currentIdx <= 0;
    const isLastBeforeRun = step === "review";
    const canNext = canAdvanceStep(
        step,
        serverEndpoint,
        patMaxUses,
        ttlSeconds,
        installMaxUses,
    );

    function goNext() {
        const next = nextWizardStep(step, currentIdx, canNext, isLastBeforeRun);
        if (next) setStep(next);
    }

    function goBack() {
        const prev = previousWizardStep(currentIdx, isFirst);
        if (prev) setStep(prev);
    }

    const reviewSummary = buildReviewSummary(t, {
        serverEndpoint,
        skipTLSVerification,
        targetOS,
        targetArch,
        ttlSeconds,
        installMaxUses,
        patMaxUses,
        autoApprove,
        pluginSpecs,
        description,
    });

    return (
        <Dialog open={open} onOpenChange={setOpen}>
            <DialogContent
                className="sm:max-w-[640px]"
                data-testid="enroll-wizard"
            >
                <DialogHeader>
                    <DialogTitle>{t("enrollment:wizard.title")}</DialogTitle>
                    <DialogDescription>
                        {t(arrived ? "prepare:arrived.hint" : "enrollment:wizard.hint")}
                    </DialogDescription>
                </DialogHeader>

                {arrived ? (
                    <Suspense fallback={<StateView state="loading" />}>
                        <ArrivedStep key={arrived.first.id} arrived={arrived.first} others={arrived.count - 1} onMore={reset} />
                    </Suspense>
                ) : (
                    <>
                        <StepIndicator current={step} />
                        <WizardStepView
                            step={step}
                            projectID={project.id}
                            presets={presets}
                            platforms={platforms}
                            osList={osList}
                            archList={archList}
                            targetOS={targetOS}
                            targetArch={targetArch}
                            serverEndpoint={serverEndpoint}
                            skipTLSVerification={skipTLSVerification}
                            ttlSeconds={ttlSeconds}
                            installMaxUses={installMaxUses}
                            patMaxUses={patMaxUses}
                            autoApprove={autoApprove}
                            pluginSpecs={pluginSpecs}
                            description={description}
                            liveServerEndpoint={liveServerEndpoint}
                            issued={issued}
                            editingPresetID={editingPresetID}
                            reviewSummary={reviewSummary}
                            setStep={setStep}
                            setTargetOS={setTargetOS}
                            setTargetArch={setTargetArch}
                            setServerEndpoint={setServerEndpoint}
                            setSkipTLSVerification={setSkipTLSVerification}
                            setTtlSeconds={setTtlSeconds}
                            setInstallMaxUses={setInstallMaxUses}
                            setPatMaxUses={setPatMaxUses}
                            setAutoApprove={setAutoApprove}
                            setPluginSpecs={setPluginSpecs}
                            setDescription={setDescription}
                            setPresets={setPresets}
                            setEditingPresetID={setEditingPresetID}
                            onPickPreset={applyPreset}
                            onEditPreset={editPreset}
                        />
                    </>
                )}

                <WizardFooter
                    step={step}
                    submitting={submitting}
                    canNext={canNext}
                    canGenerate={!!serverEndpoint.trim()}
                    isFirst={isFirst}
                    onBack={goBack}
                    onNext={goNext}
                    onGenerate={generateCommands}
                    onFinish={finish}
                    arrived={!!arrived}
                />
            </DialogContent>
        </Dialog>
    );
}
