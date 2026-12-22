import { fireEvent, screen, waitFor, within } from "@testing-library/react";

// pickOption chooses an entry of a Radix select by keyboard, which is all
// jsdom's missing pointer capture allows.
export async function pickOption(trigger: HTMLElement, name: string | RegExp) {
    fireEvent.keyDown(trigger, { key: "Enter" });
    const option = await screen.findByRole("option", { name });
    fireEvent.keyDown(option, { key: "Enter" });
    await waitFor(() => {
        if (screen.queryByRole("option")) throw new Error("the select is still open");
    });
}

// confirmWith presses a button of the open ConfirmDialog.
export async function confirmWith(name: string | RegExp) {
    fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name }));
}
