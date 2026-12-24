import { FilePlus, FolderPlus, Plus, Upload } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuShortcut,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useT } from "@/i18n";
import { keyLabel } from "@/lib/shortcuts";

export interface CreateActions {
    onNewFile: () => void;
    onNewFolder: () => void;
    onUploadHere: () => void;
}

/** What can be added to the folder. The menu of the empty area has the same, but a full folder has none. */
export default function AddMenu({ create }: { create?: CreateActions }) {
    const t = useT();
    if (!create) return null;
    const { onNewFile, onNewFolder, onUploadHere } = create;
    return (
        <DropdownMenu>
            <DropdownMenuTrigger asChild>
                <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t("files:actions.add")}
                    title={t("files:actions.add")}
                    data-testid="files-add"
                >
                    <Plus className="size-3.5" />
                </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="min-w-[180px]">
                <DropdownMenuItem onSelect={onUploadHere}>
                    <Upload />
                    {t("files:actions.upload")}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={onNewFolder}>
                    <FolderPlus />
                    {t("files:actions.newFolder")}
                    <DropdownMenuShortcut>{keyLabel("files.newFolder")}</DropdownMenuShortcut>
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={onNewFile}>
                    <FilePlus />
                    {t("files:actions.newFile")}
                </DropdownMenuItem>
            </DropdownMenuContent>
        </DropdownMenu>
    );
}
