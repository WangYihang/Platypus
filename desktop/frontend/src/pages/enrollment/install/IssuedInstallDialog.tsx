import { useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import Mono from "../../../components/Mono";
import { IssueInstallResponse } from "../../../lib/api";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import DownloaderPicker, {
    defaultDownloader,
} from "../../fleet/enroll/DownloaderPicker";
import SecretDialog from "@/components/SecretDialog";
import { projectHref } from "@/layout/nav";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

import InstallCommand from "./InstallCommand";
import LookOnlySwitch from "./LookOnlySwitch";
import SkipTLSSwitch from "./SkipTLSSwitch";
import ThroughHosts from "./ThroughHosts";

interface Props {
    result: IssueInstallResponse | null;
    projectSlug: string;
    onClose: () => void;
}

// Shows a new install command, as a script (`curl … | sh`) and as a bundle (`platypus-agent
// <pinst_…>`) for a host that has the agent already. Both use the same token, so only one
// of them is to be run. Closing goes to the hosts with `?await=enroll`.
export default function IssuedInstallDialog({
    result,
    projectSlug,
    onClose,
}: Props) {
    const t = useT();
    const navigate = useNavigate();
    const [tab, setTab] = useState<"script" | "bundle">("script");
    const [downloader, setDownloader] = useState<string>(
        defaultDownloader(result?.target_os),
    );
    const [skipTLS, setSkipTLS] = useState(result?.skip_tls_verify ?? false);
    const [lookOnly, setLookOnly] = useState(false);

    function done() {
        onClose();
        toast(t("enrollment:issued.next"), {
            action: {
                label: t("enrollment:issued.openHosts"),
                onClick: () => void navigate(`${projectHref(projectSlug, "hosts")}?await=enroll`),
            },
        });
    }

    const { scriptCommands, scriptOneLiner, bundleOneLiner, macosCurl } = useCommands(result, skipTLS, downloader);
    const uses = result?.max_uses ?? 1;

    return (
        <SecretDialog
            open={result !== null}
            title={t("enrollment:issued.title")}
            description={
                uses > 1
                    ? t("enrollment:issued.times", { count: uses })
                    : t("enrollment:issued.once")
            }
            onSaved={done}
        >
            <Tabs value={tab} onValueChange={(v) => setTab(v as "script" | "bundle")}>
                <TabsList>
                    {/* i18n-ignore: a shell command */}
                    <TabsTrigger value="script">script | sh</TabsTrigger>
                    <TabsTrigger value="bundle">{t("enrollment:issued.bundle")}</TabsTrigger>
                </TabsList>
                <TabsContent value="script" className="mt-3 text-xs text-text-muted">
                    {t("enrollment:issued.scriptHint")}
                </TabsContent>
                <TabsContent value="bundle" className="mt-3 text-xs text-text-muted">
                    <Trans k="enrollment:issued.bundleHint" parts={{ code: <Mono /> }} />
                </TabsContent>
            </Tabs>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-text-muted">
                <div className="flex items-center gap-2">
                    {t("enrollment:issued.downloader")}
                    <DownloaderPicker
                        value={downloader}
                        onChange={setDownloader}
                        available={Object.keys(scriptCommands)}
                        targetOS={result?.target_os}
                    />
                </div>
                {result && <SkipTLSSwitch result={result} checked={skipTLS} onChange={setSkipTLS} />}
            </div>
            <LookOnlySwitch os={result?.target_os} checked={lookOnly} onChange={setLookOnly} />
            <InstallCommand text={tab === "script" ? scriptOneLiner : bundleOneLiner} lookOnly={lookOnly} />
            {tab === "script" && macosCurl && (
                <p className="text-xs text-text-muted" data-testid="macos-curl-ca">
                    {t("enrollment:issued.macosCurlCa")}
                </p>
            )}
            {result && <ThroughHosts result={result} lookOnly={lookOnly} />}
        </SecretDialog>
    );
}

function useCommands(result: IssueInstallResponse | null, skipTLS: boolean, downloader: string) {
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
    // macOS ships only curl among these tools, and its built-in curl has
    // not always read a CA that the server made. Warn before the user hits
    // a certificate error, but only when the command actually carries a CA
    // (the server made its own) and the check is on.
    const macosCurl =
        result?.target_os === "darwin" &&
        !skipTLS &&
        (scriptCommands.curl ?? "").includes("--cacert");
    return { scriptCommands, scriptOneLiner, bundleOneLiner, macosCurl };
}
