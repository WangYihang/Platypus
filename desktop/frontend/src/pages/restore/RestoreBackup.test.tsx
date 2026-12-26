import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { Restore } from "@/lib/api/restore";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/retryWait", () => ({ wait: () => new Promise((r) => setTimeout(r)), waitFor: () => 0 }));

import RestoreBackup from "./RestoreBackup";

const PART = 4;
const KEY = "the key";
const about = { version: "v2.0.0", at: "2026-01-01T00:00:00Z", hosts: 7, users: 2 };

// newServer answers like a server without accounts.
class NewServer {
    state: Restore = { state: "uploading", size: 0, received: 0, about: null };
    info = { product: "platypus", admin_bootstrapped: false, can_restore: true };
    /** What becomes of the whole file, and of the confirmed restore. */
    checked: Partial<Restore> = { state: "ready", about };
    restored = () => { this.info.admin_bootstrapped = true; this.key = ""; };
    key = KEY;
    refusal = 404;
    /** The next parts that arrive without an answer. */
    lost = 0;
    parts: string[] = [];

    fetch = async (url: string, init: RequestInit = {}): Promise<Response> => {
        const path = new URL(url).pathname.replace("/api/v1/", "");
        if (path === "auth/info") return Response.json(this.info);
        const body = typeof init.body === "string" ? (JSON.parse(init.body) as Record<string, string>) : {};
        const step = `${init.method ?? "GET"} ${path.replace("setup/restore", "")}`;
        if (step === "POST ") {
            if (body.secret !== "right") return Response.json({ error: "invalid secret" }, { status: 401 });
            this.state.size = Number(body.size);
            return Response.json({ key: KEY, part_size: PART });
        }
        if (new Headers(init.headers).get("Authorization") !== `Bearer ${this.key}`) return Response.json({ error: "refused" }, { status: this.refusal });
        switch (step) {
            case "PUT /part":
                await this.part(Number(new URL(url).searchParams.get("offset")), init.body as Blob);
                break;
            case "POST /unlock":
                this.state = body.password === "good" ? { ...this.state, problem: undefined, about } : { ...this.state, problem: "wrong_password" };
                break;
            case "POST /confirm":
                this.state = { ...this.state, state: "restoring" };
                this.restored();
                break;
            case "DELETE ":
                return new Response(null, { status: 204 });
        }
        this.checkWhole();
        return Response.json(this.state);
    };

    private checkWhole() {
        const { about: unlocked, state, received, size } = this.state;
        if (unlocked && state === "uploading" && received === size) Object.assign(this.state, this.checked);
    }

    private async part(offset: number, body: Blob) {
        expect(offset).toBe(this.state.received);
        const text = await body.text();
        this.parts.push(text);
        this.state.received += text.length;
        if (this.lost-- > 0) throw new TypeError("Failed to fetch");
    }
}

let server: NewServer;
const onSignIn = vi.fn();
const type = (label: RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

async function fill(password = "good") {
    render(<RestoreBackup url="https://new.example" secret="right" onBack={vi.fn()} onSignIn={onSignIn} />);
    fireEvent.change(await screen.findByLabelText("Backup file"), { target: { files: [new File(["0123456789"], "b.age")] } });
    type(/^Password of the backup/, password);
    click("Upload and check");
}

describe("RestoreBackup", () => {
    beforeEach(() => {
        server = new NewServer();
        vi.stubGlobal("fetch", (url: string, init?: RequestInit) => server.fetch(url, init));
        onSignIn.mockClear();
    });
    afterEach(() => vi.unstubAllGlobals());

    it("uploads in parts, shows what is in the backup, and restores it", async () => {
        await fill();
        await screen.findByText("The backup is complete");
        expect(server.parts).toEqual(["0123", "4567", "89"]);
        expect(screen.getByText("v2.0.0")).toBeTruthy();
        expect(screen.getByText("7")).toBeTruthy();
        expect(screen.getByText(/Keep the old server off/)).toBeTruthy();
        click("Restore and start again");
        await screen.findByText("The backup is restored");
        click("To the sign-in");
        expect(onSignIn).toHaveBeenCalled();
    });

    it("asks for another secret, and keeps the file", async () => {
        await fill();
        // Leave and try with a wrong one.
        await screen.findByText("The backup is complete");
        click("Cancel");
        await screen.findByLabelText(/^Server secret/);
        type(/^Server secret/, "wrong");
        fireEvent.change(screen.getByLabelText("Backup file"), { target: { files: [new File(["x"], "again.age")] } });
        click("Upload and check");
        await screen.findByRole("alert");
        expect(screen.getByText(/again\.age/)).toBeTruthy();
    });

    it("sends only the first part before the password is right", async () => {
        await fill("bad");
        await screen.findByText(/not the password of the backup/);
        expect(server.parts).toEqual(["0123"]);
        type(/^Password of the backup/, "good");
        click("Go on");
        await screen.findByText("The backup is complete");
        expect(server.parts.join("")).toBe("0123456789");
    });

    it("goes on where the server is after a lost answer", async () => {
        server.lost = 2;
        await fill();
        await screen.findByText("The backup is complete");
        expect(server.parts.join("")).toBe("0123456789");
    });

    it.each<[NonNullable<Restore["problem"]>, RegExp]>([
        ["not_a_backup", /not a backup of Platypus/],
        ["damaged", /incomplete or was changed/],
        ["newer_version", /version v2\.0\.0, which is newer/],
        ["other_edition", /another edition/],
        ["other_key", /print-kek/],
        ["no_space", /not enough room/],
    ])("explains %s and that the server is unchanged", async (problem, text) => {
        server.checked = { state: "failed", problem, error: "raw" };
        await fill();
        const page = await screen.findByTestId("restore-backup");
        await waitFor(() => expect(page.textContent).toMatch(text));
        expect(page.textContent).toContain("This server is as it was");
    });

    it("says why the server could not be replaced, and that its secret is new", async () => {
        server.restored = () => { server.state = { ...server.state, state: "failed", problem: "failed", error: "the disk is read-only" }; };
        await fill();
        await screen.findByText("The backup is complete");
        click("Restore and start again");
        await screen.findByText(/the disk is read-only/);
        expect(screen.getByText(/has a new server secret/)).toBeTruthy();
    });

    it("does not say that it is done when somebody made an account meanwhile", async () => {
        server.restored = () => { Object.assign(server, { key: "", refusal: 409 }).info.admin_bootstrapped = true; };
        await fill();
        await screen.findByText("The backup is complete");
        click("Restore and start again");
        await screen.findByText(/refused/);
        expect(screen.queryByText("The backup is restored")).toBeNull();
    });

    it("takes no backup on a server with accounts", async () => {
        server.info.admin_bootstrapped = true;
        server.info.can_restore = false;
        render(<RestoreBackup url="https://new.example" secret="" onBack={vi.fn()} onSignIn={onSignIn} />);
        await screen.findByText(/has accounts already/);
        expect(screen.queryByLabelText("Backup file")).toBeNull();
    });
});
