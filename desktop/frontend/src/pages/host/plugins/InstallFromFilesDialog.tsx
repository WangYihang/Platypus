import { ReactNode, useRef, useState } from "react";

import { useMutation, useQuery } from "@tanstack/react-query";
import { CheckCircle2, CircleDashed, FileUp } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import CapabilityConfirmDialog from "@/components/CapabilityConfirmDialog";
import FileDropZone from "@/components/FileDropZone";
import { palette, radius, space } from "@/layout/theme";
import {
    InstallResult,
    PluginBundleInfo,
    inspectPluginManifest,
    installFromFiles,
} from "@/lib/api/agents/plugins";
import { useResetOnOpen } from "@/lib/useOnValueChange";

import { InstallingView, InstallResultView } from "./InstallProgressView";
import { explainInstallError, installFailureHint } from "./installErrors";
import {
    PLUGIN_FILE_ACCEPT,
    PLUGIN_FILE_SLOTS,
    PluginFiles,
    addPluginFiles,
    fileBytes,
    missingSlots,
} from "./pluginFiles";

interface Props {
    open: boolean;
    projectID: string;
    /** The host's agent_id, as for InstallFromMarketplaceDialog. */
    agentID: string;
    onClose: () => void;
    onInstalled: (pluginID: string) => void;
}

// InstallFromFilesDialog installs a plugin the operator built and
// signed themselves (#509):
//
//   1. PICK     — choose or drop plugin.yaml, the .wasm, its .minisig
//                 and the publisher's .pub; the server reads the
//                 manifest (no YAML parser here) and the dialog shows
//                 the id, version, publisher key id and capabilities
//   2. CONFIRM  — CapabilityConfirmDialog, as for the marketplace
//   3. PROGRESS — the inline install route; the agent verifies the
//                 signature and pins the public key to its key id
//
// The public key is not in the manifest (signature.key_id only names
// it), so the operator picks the .pub that `plugin keygen` wrote.
export default function InstallFromFilesDialog({
    open,
    projectID,
    agentID,
    onClose,
    onInstalled,
}: Props) {
    const [files, setFiles] = useState<PluginFiles>({});
    const [ignored, setIgnored] = useState<string[]>([]);
    const [confirming, setConfirming] = useState(false);
    const [result, setResult] = useState<InstallResult | null>(null);
    const [installError, setInstallError] = useState<string | null>(null);

    useResetOnOpen(open, () => {
        setFiles({});
        setIgnored([]);
        setConfirming(false);
        setResult(null);
        setInstallError(null);
    });

    const inspect = useBundleInspection(files, open);
    const info = inspect.data;

    const install = useMutation({
        mutationFn: async (granted: string[]) => sendInstall(projectID, agentID, files, info!, granted),
        onSuccess: (res) => {
            setConfirming(false);
            setResult(res);
            if (res.status === "installed") {
                toast.success(`Installed ${res.plugin_id}`);
                onInstalled(res.plugin_id);
            }
        },
        onError: (err) => {
            setConfirming(false);
            const msg = explainInstallError(err);
            setInstallError(msg);
            toast.error(msg);
        },
    });

    const addFiles = (picked: File[]) => {
        const next = addPluginFiles(files, picked);
        setFiles(next.files);
        setIgnored(next.ignored);
        setInstallError(null);
    };
    const ready = missingSlots(files).length === 0 && !!info && !info.key_id_error;

    return (
        <>
            <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
                <DialogContent className="max-w-2xl">
                    <DialogHeader>
                        <DialogTitle>Install from files</DialogTitle>
                        <DialogDescription>
                            Install a plugin you built and signed. The agent checks
                            the signature and trusts your public key for its key id.
                        </DialogDescription>
                    </DialogHeader>
                    {result ? (
                        <InstallResultView
                            result={result}
                            hint={installFailureHint(result)}
                            onClose={onClose}
                            onReset={() => setResult(null)}
                        />
                    ) : install.isPending ? (
                        <InstallingView />
                    ) : (
                        <PickBody
                            files={files}
                            ignored={ignored}
                            onAdd={addFiles}
                            info={info}
                            inspecting={inspect.isFetching}
                            inspectError={inspect.error}
                            installError={installError}
                            ready={ready}
                            onCancel={onClose}
                            onNext={() => setConfirming(true)}
                        />
                    )}
                </DialogContent>
            </Dialog>

            <CapabilityConfirmDialog
                open={confirming && !!info}
                onOpenChange={(next) => !next && setConfirming(false)}
                pluginID={info?.plugin_id ?? ""}
                pluginVersion={info?.version ?? ""}
                pluginName={info?.name ?? ""}
                declared={info?.capabilities ?? []}
                onApprove={(granted) => install.mutate(granted)}
            />
        </>
    );
}

function fileKey(f: File | undefined): string {
    return f ? `${f.name}:${f.size}:${f.lastModified}` : "";
}

/** The server's reading of the picked manifest, checked against the
 *  picked public key. */
function useBundleInspection(files: PluginFiles, open: boolean) {
    return useQuery({
        queryKey: ["plugin-inspect", fileKey(files.manifest), fileKey(files.pubkey)],
        queryFn: async (): Promise<PluginBundleInfo> => {
            const manifest = await fileBytes(files.manifest!);
            const pub = files.pubkey ? new TextDecoder().decode(await fileBytes(files.pubkey)) : "";
            return inspectPluginManifest(manifest, pub);
        },
        enabled: open && !!files.manifest,
        retry: false,
        refetchOnWindowFocus: false,
    });
}

async function sendInstall(
    projectID: string,
    agentID: string,
    files: PluginFiles,
    info: PluginBundleInfo,
    granted: string[],
): Promise<InstallResult> {
    const [manifest, wasm, signature, pub] = await Promise.all(
        [files.manifest, files.wasm, files.signature, files.pubkey].map((f) => fileBytes(f!)),
    );
    return installFromFiles(projectID, agentID, {
        pluginID: info.plugin_id,
        version: info.version,
        publisherPubkey: new TextDecoder().decode(pub),
        manifest: manifest!,
        wasm: wasm!,
        signature: signature!,
        grantedCapabilities: granted,
    });
}

interface PickBodyProps {
    files: PluginFiles;
    ignored: string[];
    onAdd: (files: File[]) => void;
    info: PluginBundleInfo | undefined;
    inspecting: boolean;
    inspectError: unknown;
    installError: string | null;
    ready: boolean;
    onCancel: () => void;
    onNext: () => void;
}

function PickBody(p: PickBodyProps) {
    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <FilePicker onAdd={p.onAdd} />
            <SlotList files={p.files} />
            {p.ignored.length > 0 && (
                <Note tone="muted">Not a plugin file, ignored: {p.ignored.join(", ")}</Note>
            )}
            {p.inspecting && !p.info && <Note tone="muted">Reading the manifest…</Note>}
            {p.inspectError ? <Note tone="danger">{explainInstallError(p.inspectError)}</Note> : null}
            {p.info && <ManifestSummary info={p.info} />}
            {p.installError && <Note tone="danger">{p.installError}</Note>}
            <DialogFooter>
                <Button variant="outline" onClick={p.onCancel}>
                    Cancel
                </Button>
                <Button onClick={p.onNext} disabled={!p.ready}>
                    Review capabilities
                </Button>
            </DialogFooter>
        </div>
    );
}

function FilePicker({ onAdd }: { onAdd: (files: File[]) => void }) {
    const input = useRef<HTMLInputElement>(null);
    return (
        <FileDropZone onDrop={onAdd}>
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    gap: space[3],
                    padding: space[4],
                    border: `1px dashed ${palette.border}`,
                    borderRadius: radius.md,
                    background: palette.surface,
                }}
            >
                <FileUp className="size-5" style={{ color: palette.textMuted }} />
                <span style={{ flex: 1, fontSize: 12, color: palette.textSecondary }}>
                    Drop plugin.yaml, the .wasm, its .minisig and your .pub here, or
                    choose them (all at once or one by one).
                </span>
                <Button size="sm" variant="outline" onClick={() => input.current?.click()}>
                    Choose files
                </Button>
                <input
                    ref={input}
                    type="file"
                    multiple
                    accept={PLUGIN_FILE_ACCEPT}
                    aria-label="Plugin files"
                    style={{ display: "none" }}
                    onChange={(e) => {
                        onAdd(Array.from(e.target.files ?? []));
                        e.target.value = "";
                    }}
                />
            </div>
        </FileDropZone>
    );
}

function SlotList({ files }: { files: PluginFiles }) {
    return (
        <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 4 }}>
            {PLUGIN_FILE_SLOTS.map(({ slot, label, hint }) => {
                const f = files[slot];
                return (
                    <li key={slot} style={{ display: "flex", alignItems: "center", gap: space[2], fontSize: 12 }}>
                        {f ? (
                            <CheckCircle2 className="size-4" style={{ color: palette.success }} />
                        ) : (
                            <CircleDashed className="size-4" style={{ color: palette.textMuted }} />
                        )}
                        <span style={{ width: 150, color: palette.textSecondary }}>{label}</span>
                        <span style={{ fontFamily: "monospace", color: f ? palette.textPrimary : palette.textMuted }}>
                            {f ? f.name : `missing (${hint})`}
                        </span>
                    </li>
                );
            })}
        </ul>
    );
}

function ManifestSummary({ info }: { info: PluginBundleInfo }) {
    const rows: [string, string][] = [
        ["Plugin", `${info.name} (${info.plugin_id})`],
        ["Version", info.version],
        ["Author", info.author || "—"],
        ["Publisher key id", info.manifest_key_id],
    ];
    if (info.publisher_key_id) rows.push(["Public key", info.publisher_key_id]);
    return (
        <section
            aria-label="Manifest"
            style={{
                border: `1px solid ${palette.border}`,
                borderRadius: radius.md,
                padding: space[3],
                display: "grid",
                gap: 4,
            }}
        >
            {rows.map(([k, v]) => (
                <div key={k} style={{ display: "flex", gap: space[2], fontSize: 12 }}>
                    <span style={{ width: 130, color: palette.textMuted }}>{k}</span>
                    <span style={{ fontFamily: "monospace", color: palette.textPrimary }}>{v}</span>
                </div>
            ))}
            <div style={{ display: "flex", gap: space[2], fontSize: 12, alignItems: "baseline" }}>
                <span style={{ width: 130, color: palette.textMuted }}>Requests</span>
                <span style={{ display: "flex", flexWrap: "wrap", gap: 4 }}>
                    {info.capabilities.map((c) => (
                        <Badge key={c.family} variant="outline">
                            {c.family}
                        </Badge>
                    ))}
                </span>
            </div>
            {info.key_id_error && <Note tone="danger">{info.key_id_error}. Pick the .pub that matches the key the plugin was signed with.</Note>}
        </section>
    );
}

function Note({ tone, children }: { tone: "muted" | "danger"; children: ReactNode }) {
    return (
        <div
            role={tone === "danger" ? "alert" : undefined}
            style={{ fontSize: 12, color: tone === "danger" ? palette.danger : palette.textMuted }}
        >
            {children}
        </div>
    );
}
