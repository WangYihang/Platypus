import { useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import Mono from "../../../components/Mono";
import { IssueInstallResponse } from "../../../lib/api";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import DownloaderPicker, {
    defaultDownloader,
} from "../../fleet/enroll/DownloaderPicker";
import SecretDialog from "@/components/SecretDialog";
import CopyBlock from "@/components/CopyBlock";
import { projectHref } from "@/layout/nav";

interface Props {
    result: IssueInstallResponse | null;
    projectSlug: string;
    onClose: () => void;
}

// IssuedInstallDialog renders the freshly-issued install command in
// two parallel shapes:
//
//  • script — `curl ... | sh` — the default; downloads the agent
//    binary + runs it. Fastest path on a stock Linux box.
//  • bundle — `platypus-agent <pinst_…>` — for offline / scripted
//    flows (Ansible, cloud-init, air-gapped) where shell-script
//    execution isn't desirable. The agent binary is presumed to
//    already be on the box.
//
// Both consume the same install token (one use per fetch), so the
// operator picks one or the other for this push. After dismissing the
// dialog, the page redirects to Fleet with `?await=enroll` so the
// EnrollmentWaitBanner picks up the next dial-back.
export default function IssuedInstallDialog({
    result,
    projectSlug,
    onClose,
}: Props) {
    const navigate = useNavigate();
    const [tab, setTab] = useState<"script" | "bundle">("script");
    const [downloader, setDownloader] = useState<string>(
        defaultDownloader(result?.target_os),
    );
    // Default ON: Platypus servers most commonly first-boot with a
    // self-signed cert, so the rendered command needs to skip
    // verification to actually run. Operators with a real cert turn
    // it off to copy a stricter, MITM-resistant one-liner.
    const [skipTLS, setSkipTLS] = useState<boolean>(true);

    function done() {
        onClose();
        toast("New agents appear under Hosts a few seconds after the command runs.", {
            action: {
                label: "Open Hosts",
                onClick: () => void navigate(`${projectHref(projectSlug, "hosts")}?await=enroll`),
            },
        });
    }

    // Pick the per-flavour map for both the script and bundle tabs.
    // Both are server-rendered; the FE just selects by downloader
    // key. Older server builds without these maps fall back to the
    // legacy install_command for the script side and degrade the
    // bundle one-liner gracefully.
    const scriptCommands = useMemo<Record<string, string>>(() => {
        if (!result) return {};
        const fromServer = skipTLS
            ? result.install_commands
            : result.install_commands_strict;
        if (fromServer && Object.keys(fromServer).length > 0) {
            return fromServer;
        }
        return { [defaultDownloader(result.target_os)]: result.install_command };
    }, [result, skipTLS]);

    const bundleCommands = useMemo<Record<string, string>>(() => {
        if (!result) return {};
        const fromServer = skipTLS
            ? result.bundle_commands
            : result.bundle_commands_strict;
        return fromServer ?? {};
    }, [result, skipTLS]);

    const scriptOneLiner = result
        ? scriptCommands[downloader] ?? result.install_command
        : "";
    const bundleOneLiner = bundleCommands[downloader] ?? "";

    return (
        <SecretDialog
            open={result !== null}
            title="Install command generated"
            description={
                (result?.max_uses ?? 1) > 1
                    ? `This link can be fetched up to ${result?.max_uses} times.`
                    : "This link can be fetched once."
            }
            onSaved={done}
        >
            <Tabs value={tab} onValueChange={(v) => setTab(v as "script" | "bundle")}>
                <TabsList>
                    <TabsTrigger value="script">script | sh</TabsTrigger>
                    <TabsTrigger value="bundle">offline bundle</TabsTrigger>
                </TabsList>
                <TabsContent value="script" className="mt-3 text-xs text-text-muted">
                    Run on the target machine. Downloads the agent binary, then enrols using the freshly-minted
                    PAT.
                </TabsContent>
                <TabsContent value="bundle" className="mt-3 text-xs text-text-muted">
                    For offline or scripted hosts where <Mono>| sh</Mono> isn't appropriate. The downloader
                    returns a self-contained <Mono>pinst_</Mono> token; pipe it straight to{" "}
                    <Mono>platypus-agent</Mono> (binary must already be on the host).
                </TabsContent>
            </Tabs>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-text-muted">
                <div className="flex items-center gap-2">
                    Downloader
                    <DownloaderPicker
                        value={downloader}
                        onChange={setDownloader}
                        available={Object.keys(scriptCommands)}
                        targetOS={result?.target_os}
                    />
                </div>
                <label
                    className="flex cursor-pointer items-center gap-2"
                    title="Skip TLS verification on the install endpoint. Default ON because most Platypus servers first-boot with a self-signed cert. Turn off when the server has a real, system-trusted cert."
                >
                    <Switch checked={skipTLS} onCheckedChange={setSkipTLS} data-testid="skip-tls-toggle" />
                    Skip TLS verification
                </label>
            </div>
            <CopyBlock text={tab === "script" ? scriptOneLiner : bundleOneLiner} />
        </SecretDialog>
    );
}
