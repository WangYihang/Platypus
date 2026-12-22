import CopyButton from "@/components/CopyButton";

/** Copies the names of the hosts a bulk action did not succeed on, one per line. */
export default function CopyFailedHostsButton({ names }: { names: readonly string[] }) {
    if (names.length === 0) return null;
    return (
        <div className="ml-auto">
            <CopyButton
                text={names.join("\n")}
                label="Copy failed hosts"
                successMessage={`Copied ${names.length} host name${names.length === 1 ? "" : "s"}`}
            />
        </div>
    );
}
