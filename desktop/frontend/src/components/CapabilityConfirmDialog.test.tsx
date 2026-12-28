import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

import { setLanguage } from "@/i18n";

import CapabilityConfirmDialog, {
    DeclaredCapability,
} from "./CapabilityConfirmDialog";

// The gate before every plugin install: nothing is granted by default, a collection grants
// only what the plugin declares, the scopes of the manifest are shown, and onApprove gets
// the chosen families.

const declared: DeclaredCapability[] = [
    {
        family: "fs.read",
        paths: ["/proc", "/etc"],
    },
    {
        family: "exec",
        commands: ["/usr/bin/curl"],
    },
    {
        family: "log",
    },
];

function baseProps(overrides: Partial<React.ComponentProps<typeof CapabilityConfirmDialog>> = {}) {
    return {
        open: true,
        onOpenChange: vi.fn(),
        pluginID: "com.example.test",
        pluginVersion: "1.0.0",
        pluginName: "Test Plugin",
        declared,
        onApprove: vi.fn(),
        ...overrides,
    } as React.ComponentProps<typeof CapabilityConfirmDialog>;
}

describe("<CapabilityConfirmDialog>", () => {
    afterEach(() => setLanguage("en-US"));

    it("shows the plugin name + version in the header", () => {
        render(<CapabilityConfirmDialog {...baseProps()} />);
        expect(screen.getByText(/Test Plugin/i)).toBeInTheDocument();
        expect(screen.getByText(/1\.0\.0/)).toBeInTheDocument();
    });

    it("shows a translated name and still the plugin's own, with its id", async () => {
        await setLanguage("zh-CN");
        render(<CapabilityConfirmDialog {...baseProps({ description: "Tests.", translations: { zh: { name: "测试插件" } } })} />);
        expect(screen.getByRole("heading")).toHaveTextContent("测试插件");
        expect(screen.getByText(/^Test Plugin ·/)).toHaveTextContent("Test Plugin · com.example.test");
        expect(screen.getByText("Tests.")).toBeInTheDocument();
    });

    it("offers the collections", () => {
        render(<CapabilityConfirmDialog {...baseProps()} />);
        expect(screen.getByRole("button", { name: /read-only inspection/i })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /file management/i })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /process control/i })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /network access/i })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /full access/i })).toBeInTheDocument();
    });

    it("explains the patterns in paths, where there are any", () => {
        const { rerender } = render(<CapabilityConfirmDialog {...baseProps()} />);
        expect(screen.queryByText(/^In a path/)).not.toBeInTheDocument();
        rerender(<CapabilityConfirmDialog {...baseProps({ declared: [{ family: "fs.read", paths: ["/run/postgresq?"] }] })} />);
        expect(screen.getByText(/^In a path/)).toHaveTextContent("/pro? fits the folder /proc, but not what is in it.");
    });

    it("renders one row per declared capability", () => {
        render(<CapabilityConfirmDialog {...baseProps()} />);
        // Family labels come from capabilityMeta — match against the
        // human-readable label so the test stays decoupled from the
        // raw family string.
        expect(screen.getByText(/Filesystem read/i)).toBeInTheDocument();
        expect(screen.getByText(/Execute commands/i)).toBeInTheDocument();
        expect(screen.getByText(/Logging/i)).toBeInTheDocument();
    });

    it("starts with no capabilities granted (security-first default)", () => {
        const onApprove = vi.fn();
        render(<CapabilityConfirmDialog {...baseProps({ onApprove })} />);
        const install = screen.getByRole("button", { name: /^install$/i });
        fireEvent.click(install);
        expect(onApprove).toHaveBeenCalledWith([]);
    });

    it("starts with what is given ticked, and says what is missing without the rest", () => {
        const onApprove = vi.fn();
        render(<CapabilityConfirmDialog {...baseProps({ onApprove, ticked: ["fs.read", "log"] })} />);
        expect(screen.getByText(/runs none of these commands/)).toBeInTheDocument();
        expect(screen.queryByText(/cannot read files/)).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: /^install$/i }));
        expect(onApprove).toHaveBeenCalledWith(["fs.read", "log"]);
    });

    it("propagates ticked families through onApprove", async () => {
        const onApprove = vi.fn();
        render(<CapabilityConfirmDialog {...baseProps({ onApprove })} />);

        const fsRead = screen.getByRole("checkbox", { name: /filesystem read/i });
        fireEvent.click(fsRead);

        const install = screen.getByRole("button", { name: /^install$/i });
        fireEvent.click(install);

        await waitFor(() => {
            expect(onApprove).toHaveBeenCalledWith(["fs.read"]);
        });
    });

    it("clicking a collection grants its declared families in one shot", async () => {
        const onApprove = vi.fn();
        render(<CapabilityConfirmDialog {...baseProps({ onApprove })} />);

        // "Read-only inspection" wants log + sysinfo + fs.read + kv.
        // The plugin only declares fs.read + exec + log, so the click
        // should grant exactly { fs.read, log } — sysinfo / kv are
        // ignored because the plugin never asked for them.
        fireEvent.click(screen.getByRole("button", { name: /read-only inspection/i }));

        const install = screen.getByRole("button", { name: /^install$/i });
        fireEvent.click(install);

        await waitFor(() => {
            expect(onApprove).toHaveBeenCalled();
        });
        const granted = (onApprove.mock.calls[0]![0] as string[]).slice().sort();
        expect(granted).toEqual(["fs.read", "log"]);
    });

    it("the Custom card resets the grant set", async () => {
        const onApprove = vi.fn();
        render(<CapabilityConfirmDialog {...baseProps({ onApprove })} />);

        // Pick the broadest preset, then click Custom to wipe it.
        fireEvent.click(screen.getByRole("button", { name: /full access/i }));
        fireEvent.click(screen.getByRole("button", { name: /custom \/ clear/i }));

        const install = screen.getByRole("button", { name: /^install$/i });
        fireEvent.click(install);
        await waitFor(() => {
            expect(onApprove).toHaveBeenCalledWith([]);
        });
    });

    it("shows every path and command without a click", () => {
        render(<CapabilityConfirmDialog {...baseProps()} />);
        expect(screen.getByText("/proc")).toBeInTheDocument();
        expect(screen.getByText("/etc")).toBeInTheDocument();
        expect(screen.getByText("/usr/bin/curl")).toBeInTheDocument();
    });

    it("marks high-risk collections so an operator review notices them", () => {
        render(<CapabilityConfirmDialog {...baseProps()} />);
        expect(screen.getAllByText(/high risk/i).length).toBeGreaterThan(0);
    });

    it("cannot be approved before the capabilities are read, or when they cannot be", () => {
        const props = baseProps({ declared: undefined });
        const { rerender } = render(<CapabilityConfirmDialog {...props} />);
        expect(screen.getByRole("button", { name: /^install$/i })).toBeDisabled();
        rerender(<CapabilityConfirmDialog {...props} error={new Error("no such version")} />);
        expect(screen.getByText(/no such version/i)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /^install$/i })).toBeDisabled();
    });

    it("Cancel does not call onApprove", () => {
        const onApprove = vi.fn();
        const onOpenChange = vi.fn();
        render(<CapabilityConfirmDialog {...baseProps({ onApprove, onOpenChange })} />);
        fireEvent.click(screen.getByRole("button", { name: /cancel/i }));
        expect(onApprove).not.toHaveBeenCalled();
        expect(onOpenChange).toHaveBeenCalledWith(false);
    });

    it("orders high-risk families above low-risk ones", () => {
        render(<CapabilityConfirmDialog {...baseProps()} />);
        const labels = screen
            .getAllByRole("checkbox")
            .map((cb) => cb.getAttribute("aria-label") ?? "");
        const execIdx = labels.findIndex((l) => l.match(/execute commands/i));
        const logIdx = labels.findIndex((l) => l.match(/logging/i));
        expect(execIdx).toBeGreaterThanOrEqual(0);
        expect(logIdx).toBeGreaterThanOrEqual(0);
        expect(execIdx).toBeLessThan(logIdx);
    });
});
