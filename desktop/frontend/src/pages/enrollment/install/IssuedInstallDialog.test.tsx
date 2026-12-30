import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { expect, it } from "vitest";

import type { IssueInstallResponse } from "@/lib/api";

import IssuedInstallDialog from "./IssuedInstallDialog";

const issued = (certificate: IssueInstallResponse["certificate"], skip: boolean, carries = false): IssueInstallResponse => ({
    download_id: "d", download_token: "dl_d.s", expires_at: "2026-12-27T00:00:00Z", max_uses: 1, uses: 0,
    server_endpoint: "srv.example:443", certificate, skip_tls_verify: skip, carries_server_ca: carries, bundle_url: "https://srv.example/d",
    install_command: "", install_commands: { curl: "loose" }, install_commands_strict: { curl: "strict" },
    bundle_commands: { curl: "bundle-loose" }, bundle_commands_strict: { curl: "bundle-strict" },
});
const dialog = (result: IssueInstallResponse) => (
    <MemoryRouter>
        <IssuedInstallDialog result={result} projectSlug="p" onClose={() => {}} />
    </MemoryRouter>
);

it.each([
    ["trusted", false, "strict", /system's roots/],
    ["carried_ca", false, "strict", /carries the server's CA/],
    ["untrusted", true, "loose", /not from a public authority/],
    ["wrong_name", true, "loose", /does not name the address/],
    ["expired", true, "loose", /has expired/],
    ["unknown", false, "strict", /last resort/],
    ["unknown", true, "loose", /turn this off/],
] as const)("%s certificate, skip advised: %s", (certificate, skip, command, why) => {
    render(dialog(issued(certificate, skip)));
    expect(screen.getByTestId("skip-tls-toggle")).toHaveAttribute("aria-checked", String(skip));
    expect(screen.getByText(command)).toBeInTheDocument();
    expect(screen.getByTestId("server-certificate")).toHaveTextContent(why);
});

// Unknown but the command carries the server's CA: the copy says so and warns
// about a public-certificate proxy, instead of leading with the skip switch.
it("unknown certificate that carries the server's CA warns about a public proxy", () => {
    render(dialog(issued("unknown", false, true)));
    expect(screen.getByTestId("server-certificate")).toHaveTextContent(/public certificate/);
    expect(screen.getByTestId("server-certificate")).not.toHaveTextContent(/last resort/);
});

it("warns about macOS curl only when the command carries a CA", () => {
    const withCA = { curl: 'c=$(mktemp) s=$(mktemp); printf %b X >"$c" && curl --cacert "$c" Y >"$s" && sh "$s"; rm -f "$c" "$s"' };
    const { unmount } = render(dialog({ ...issued("untrusted", false), target_os: "darwin", install_commands_strict: withCA }));
    expect(screen.getByTestId("macos-curl-ca")).toBeInTheDocument();
    unmount();

    // Not on Linux, even with a carried CA.
    const linux = render(dialog({ ...issued("untrusted", false), target_os: "linux", install_commands_strict: withCA }));
    expect(screen.queryByTestId("macos-curl-ca")).toBeNull();
    linux.unmount();

    // Not on macOS when the certificate is public (no CA carried).
    render(dialog({ ...issued("trusted", false), target_os: "darwin", install_commands_strict: { curl: "curl Y" } }));
    expect(screen.queryByTestId("macos-curl-ca")).toBeNull();
});

it("keeps the choice made by hand", async () => {
    const user = userEvent.setup();
    const { rerender } = render(dialog(issued("trusted", false)));
    await user.click(screen.getByTestId("skip-tls-toggle"));
    rerender(dialog(issued("trusted", false)));
    await user.click(screen.getByRole("tab", { name: "offline bundle" }));
    expect(screen.getByText("bundle-loose")).toBeInTheDocument();
});

it("adds the look-only option to the command, or says that it cannot", async () => {
    const curl = "sh -c 'curl \"$1\" | sh' sh 'https://srv.example/i'";
    const { unmount } = render(dialog({ ...issued("trusted", false), target_os: "linux", install_commands_strict: { curl } }));
    await userEvent.click(screen.getByRole("switch", { name: "Look only" }));
    expect(screen.getByText(`env PLATYPUS_LOOK_ONLY=1 ${curl}`)).toBeInTheDocument();
    // One sentence; the lists are behind the button.
    const warning = await screen.findByTestId("look-only-warning");
    expect(warning).toHaveTextContent(/System logs and the full command lines of processes, .* can still be read/);
    expect(screen.queryByTestId("look-only-rules")).toBeNull();
    await userEvent.click(within(warning).getByRole("button", { name: "What is allowed" }));
    expect(await screen.findByTestId("look-only-rules")).toHaveTextContent(/Open terminals/);
    unmount();

    render(dialog({ ...issued("trusted", false), target_os: "windows", install_commands_strict: { powershell: "strict" } }));
    await userEvent.click(screen.getByRole("switch", { name: "Look only" }));
    expect(screen.queryByText("strict")).toBeNull();
    expect(screen.getByText(/cannot be added to this command/)).toBeInTheDocument();
    expect(await screen.findByTestId("look-only-warning")).toHaveTextContent(/not available yet on a look-only Windows host/);
});
