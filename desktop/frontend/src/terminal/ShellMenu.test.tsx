import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

vi.mock("@/lib/servers", () => ({ getActiveServerId: () => "srv1" }));

import { ShellPickerButton } from "./ShellMenu";
import { rememberShell } from "@/lib/terminalShells";

beforeEach(() => localStorage.clear());

async function openMenu(os: string | undefined, onOpen = vi.fn()) {
    const user = userEvent.setup();
    render(<ShellPickerButton os={os} hostId="h1" onOpen={onOpen} />);
    await user.click(screen.getByRole("button", { name: /open terminal with a shell/i }));
    await screen.findByRole("menu");
    return { user, onOpen };
}

const radioNames = () => screen.getAllByRole("menuitemradio").map((el) => el.textContent);

describe("<ShellPickerButton> (#500)", () => {
    it("offers the default chain and the Unix shells on Linux", async () => {
        await openMenu("linux");
        expect(radioNames()).toEqual(["Default (bash → sh)", "/bin/bash", "/bin/sh", "/bin/zsh"]);
        expect(screen.getByRole("menuitemradio", { name: /default/i })).toHaveAttribute("aria-checked", "true");
    });

    it("offers PowerShell and cmd on Windows", async () => {
        await openMenu("windows");
        expect(radioNames()).toEqual([
            "Default (powershell.exe → cmd.exe)",
            "powershell.exe",
            "pwsh.exe",
            "cmd.exe",
        ]);
    });

    it("opens the picked shell; Default opens with none", async () => {
        const { user, onOpen } = await openMenu("linux");
        await user.click(screen.getByRole("menuitemradio", { name: "/bin/sh" }));
        expect(onOpen).toHaveBeenCalledWith("/bin/sh");

        await user.click(screen.getByRole("button", { name: /open terminal with a shell/i }));
        await user.click(await screen.findByRole("menuitemradio", { name: /default/i }));
        expect(onOpen).toHaveBeenLastCalledWith("");
    });

    it("marks the host's remembered custom shell", async () => {
        rememberShell("h1", "/usr/bin/fish");
        await openMenu("linux");
        expect(screen.getByRole("menuitemradio", { name: "/usr/bin/fish" })).toHaveAttribute("aria-checked", "true");
    });

    it("opens a custom shell path and refuses a malformed one", async () => {
        const { user, onOpen } = await openMenu("linux");
        await user.click(screen.getByRole("menuitem", { name: /custom shell/i }));
        const input = await screen.findByRole("textbox", { name: /shell path/i });
        await user.type(input, " /bin/fish");
        expect(screen.getByText(/leading or trailing/i)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /^open$/i })).toBeDisabled();
        await user.clear(input);
        await user.type(input, "/usr/bin/fish{Enter}");
        await waitFor(() => expect(onOpen).toHaveBeenCalledWith("/usr/bin/fish"));
    });
});
