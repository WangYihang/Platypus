import { Copy } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { humanizeError } from "@/lib/humanizeError";

/** Copies the names of the hosts a bulk action did not succeed on, one per line. */
export default function CopyFailedHostsButton({ names }: { names: readonly string[] }) {
    const copy = async () => {
        try {
            await navigator.clipboard.writeText(names.join("\n"));
            toast.success(`Copied ${names.length} host name${names.length === 1 ? "" : "s"}`);
        } catch (e) {
            toast.error(`Copy: ${humanizeError(e)}`);
        }
    };
    return (
        <Button size="sm" variant="outline" className="ml-auto" disabled={names.length === 0} onClick={() => void copy()}>
            <Copy className="size-3.5" />
            Copy failed hosts
        </Button>
    );
}
