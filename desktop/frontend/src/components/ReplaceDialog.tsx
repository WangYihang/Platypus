import ConfirmDialog from "@/components/ConfirmDialog";
import RelativeTime from "@/components/RelativeTime";
import { formatBytes } from "@/lib/format";
import type { PendingQuestion } from "@/lib/uploadQuestions";
import { t } from "@/i18n";
import Trans from "@/i18n/Trans";

interface Props {
    question: PendingQuestion;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

/** Whether an upload may replace the file that is there. */
export default function ReplaceDialog({ question: q, open, onOpenChange }: Props) {
    const name = q.path.split("/").pop();
    const link = q.target?.link_to;
    const size = q.target ? formatBytes(q.target.size) : "";
    const parts = {
        path: <span className="font-mono break-all" />,
        time: <RelativeTime value={q.target?.modified_at ?? ""} />,
    };
    return (
        <ConfirmDialog
            open={open}
            onOpenChange={onOpenChange}
            title={q.changed ? t("transfers:replace.titleChanged", { name: name! }) : t("transfers:replace.title", { name: name! })}
            description={
                link ? (
                    <Trans k="transfers:replace.link" values={{ path: q.path, link, size }} parts={parts} />
                ) : q.target ? (
                    <Trans k="transfers:replace.existsWith" values={{ path: q.path, size }} parts={parts} />
                ) : (
                    <Trans k="transfers:replace.exists" values={{ path: q.path }} parts={parts} />
                )
            }
            confirmLabel={t("transfers:actions.replace")}
            destructive
            onConfirm={() => q.answer(true)}
        />
    );
}
