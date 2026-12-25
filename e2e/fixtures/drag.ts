import type { Locator } from "@playwright/test";

/** Drags files and folders of this machine over an element, as from the file manager. */
export async function dragOver(at: Locator, files: string[]): Promise<{ drop: () => Promise<void> }> {
    const box = (await at.boundingBox())!;
    const cdp = await at.page().context().newCDPSession(at.page());
    const send = (type: "dragEnter" | "dragOver" | "drop") =>
        cdp.send("Input.dispatchDragEvent", {
            type,
            x: box.x + box.width / 2,
            y: box.y + box.height / 2,
            data: { items: [], files, dragOperationsMask: 1 },
        });
    await send("dragEnter");
    await send("dragOver");
    return {
        drop: async () => {
            await send("drop");
            await cdp.detach();
        },
    };
}
