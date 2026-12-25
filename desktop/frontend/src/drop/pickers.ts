/** Opens the file dialog of an open terminal: the button for it is in another part of the page. */
const pickers = new Map<string, () => void>();

export const pickFor = (id: string) => pickers.get(id)?.();

export function offerPicker(id: string, pick: () => void): () => void {
    pickers.set(id, pick);
    return () => {
        if (pickers.get(id) === pick) pickers.delete(id);
    };
}
