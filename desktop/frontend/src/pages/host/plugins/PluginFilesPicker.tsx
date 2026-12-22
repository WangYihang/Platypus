// Picking the files of a self-built plugin (#509) and reading its
// manifest on the server: shared by "Install from files" on one host
// and the bulk install on many (#508).

import { ReactNode, useRef, useState } from "react";

import { useQuery } from "@tanstack/react-query";
import { CheckCircle2, CircleDashed, FileUp } from "lucide-react";

import FileDropZone from "@/components/FileDropZone";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { font, palette, radius, space } from "@/layout/theme";
import { type InstallFromFilesArgs, type PluginBundleInfo, inspectPluginManifest } from "@/lib/api/agents/plugins";

import PublisherBadge, { publisherMeaning } from "./PublisherBadge";
import { explainInstallError } from "./installErrors";
import {
    PLUGIN_FILE_ACCEPT,
    PLUGIN_FILE_SLOTS,
    type PluginFiles,
    addPluginFiles,
    fileBytes,
    missingSlots,
} from "./pluginFiles";

export type PluginFilesState = ReturnType<typeof usePluginFiles>;

/**
 * The picked files, the server's reading of their manifest, and
 * whether they are ready to install (all four picked, the public key
 * matching the manifest's key id).
 */
export function usePluginFiles(open: boolean) {
    const [files, setFiles] = useState<PluginFiles>({});
    const [ignored, setIgnored] = useState<string[]>([]);
    const inspect = useBundleInspection(files, open);
    const info = inspect.data;
    const add = (picked: File[]) => {
        const next = addPluginFiles(files, picked);
        setFiles(next.files);
        setIgnored(next.ignored);
    };
    const reset = () => {
        setFiles({});
        setIgnored([]);
    };
    const ready = missingSlots(files).length === 0 && !!info && !info.key_id_error;
    return { files, ignored, add, reset, inspect, info, ready };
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

/** The install request of the picked files, with granted capabilities. */
export async function readPluginBuild(
    files: PluginFiles,
    info: PluginBundleInfo,
    granted: string[],
): Promise<InstallFromFilesArgs> {
    const [manifest, wasm, signature, pub] = await Promise.all(
        [files.manifest, files.wasm, files.signature, files.pubkey].map((f) => fileBytes(f!)),
    );
    return {
        pluginID: info.plugin_id,
        version: info.version,
        publisherPubkey: new TextDecoder().decode(pub),
        manifest: manifest!,
        wasm: wasm!,
        signature: signature!,
        grantedCapabilities: granted,
    };
}

/** The drop zone, the four slots and what the manifest says. */
export function PluginFilesPicker({ state }: { state: PluginFilesState }) {
    const { files, ignored, add, inspect, info } = state;
    return (
        <>
            <FilePicker onAdd={add} />
            <SlotList files={files} />
            {ignored.length > 0 && <Note tone="muted">Not a plugin file, ignored: {ignored.join(", ")}</Note>}
            {inspect.isFetching && !info && <Note tone="muted">Reading the manifest…</Note>}
            {inspect.error ? <Note tone="danger">{explainInstallError(inspect.error)}</Note> : null}
            {info && <ManifestSummary info={info} />}
        </>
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
                <span style={{ flex: 1, fontSize: font.size.xs, color: palette.textSecondary }}>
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
                    <li key={slot} style={{ display: "flex", alignItems: "center", gap: space[2], fontSize: font.size.xs }}>
                        {f ? (
                            <CheckCircle2 className="size-4" style={{ color: palette.success }} />
                        ) : (
                            <CircleDashed className="size-4" style={{ color: palette.textMuted }} />
                        )}
                        <span style={{ width: 150, color: palette.textSecondary }}>{label}</span>
                        <span style={{ fontFamily: font.mono, color: f ? palette.textPrimary : palette.textMuted }}>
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
                <div key={k} style={{ display: "flex", gap: space[2], fontSize: font.size.xs }}>
                    <span style={{ width: 130, color: palette.textMuted }}>{k}</span>
                    <span style={{ fontFamily: font.mono, color: palette.textPrimary }}>{v}</span>
                </div>
            ))}
            {info.publisher_status && (
                <div style={{ display: "flex", gap: space[2], fontSize: font.size.xs, alignItems: "baseline" }}>
                    <span style={{ width: 130, color: palette.textMuted }}>Publisher</span>
                    <PublisherBadge status={info.publisher_status} keyID={info.publisher_key_id} />
                    {info.publisher_status === "unknown" && (
                        <span style={{ color: palette.textMuted }}>{publisherMeaning("unknown")}</span>
                    )}
                </div>
            )}
            <div style={{ display: "flex", gap: space[2], fontSize: font.size.xs, alignItems: "baseline" }}>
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

export function Note({ tone, children }: { tone: "muted" | "danger"; children: ReactNode }) {
    return (
        <div
            role={tone === "danger" ? "alert" : undefined}
            style={{ fontSize: font.size.xs, color: tone === "danger" ? palette.danger : palette.textMuted }}
        >
            {children}
        </div>
    );
}
