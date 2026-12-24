import { ENTRY_NAME_ATTR } from "./useRowDropTarget";

/** Whether Enter and Space press what has the keyboard. A tile of the grid is a button too, but stands for its file. */
export function pressesControl(target: EventTarget | null): boolean {
    const control = target instanceof Element ? target.closest("a, button, [role=separator]") : null;
    return control !== null && !control.hasAttribute(ENTRY_NAME_ATTR);
}
