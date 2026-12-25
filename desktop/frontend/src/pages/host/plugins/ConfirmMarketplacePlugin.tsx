import { useQuery } from "@tanstack/react-query";

import CapabilityConfirmDialog from "@/components/CapabilityConfirmDialog";
import { type MarketplacePlugin, inspectMarketplacePlugin } from "@/lib/api/marketplace";

/** What was approved: the capabilities, and the files they were read from. */
export interface MarketplaceApproval {
    granted: string[];
    buildSHA256: string;
}

// ConfirmMarketplacePlugin shows what the picked version asks for, read from its signed
// manifest. The approval names those files, so that the server installs no others.
export default function ConfirmMarketplacePlugin({
    picked,
    onCancel,
    onApprove,
}: {
    picked: MarketplacePlugin;
    onCancel: () => void;
    onApprove: (approval: MarketplaceApproval) => void;
}) {
    const build = useQuery({
        queryKey: ["marketplace", "build", picked.plugin_id, picked.version],
        queryFn: () => inspectMarketplacePlugin(picked.plugin_id, picked.version),
        // Read again for every review, and never exchanged under the reader's eyes.
        gcTime: 0,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
        retry: false,
    });
    return (
        <CapabilityConfirmDialog
            open
            onOpenChange={(open) => !open && onCancel()}
            pluginID={picked.plugin_id}
            pluginVersion={picked.version}
            pluginName={picked.name}
            declared={build.data?.capabilities}
            takesSecrets={!!build.data?.secret_fields?.length}
            error={build.error}
            onRetry={build.refetch}
            onApprove={(granted) => build.data && onApprove({ granted, buildSHA256: build.data.build_sha256 })}
        />
    );
}
