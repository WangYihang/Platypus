import CopyButton from "@/components/CopyButton";

// CopyBlock shows a command or token to copy, with its copy button.
export default function CopyBlock({ text }: { text: string }) {
    return (
        <div className="flex items-start gap-2 rounded-md border border-border bg-rail p-2">
            <code className="min-w-0 flex-1 self-center font-mono text-xs break-all whitespace-pre-wrap">
                {text}
            </code>
            <CopyButton text={text} />
        </div>
    );
}
