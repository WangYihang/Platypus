import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router-dom";

import { ApiError } from "@/lib/apiError";
import { LEVELS } from "@/pages/access/testLevels";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({
    getAccessLevels: vi.fn(),
    getAccess: vi.fn(),
    listMyPermissions: vi.fn(),
    listProjects: vi.fn(),
    checkAccess: vi.fn(),
    createToken: vi.fn(),
    changeToken: vi.fn(),
    getTokenDocument: vi.fn(),
    newSecret: vi.fn(),
    endOldSecret: vi.fn(),
}));
vi.mock("@/lib/api", () => api);
vi.mock("@/lib/auth", () => ({ getSessionUser: () => ({ id: "u", role: "viewer" }), getSession: () => ({ serverURL: "https://p.example" }) }));
vi.mock("@uiw/react-codemirror", () => ({
    default: ({ value, onChange }: { value: string; onChange: (v: string) => void }) => (
        <textarea aria-label="text" value={value} onChange={(e) => onChange(e.target.value)} />
    ),
}));

import TokenPage from "./TokenPage";

const NOTHING = { problems: [], warnings: [], added: [], removed: [], projects_added: [], projects_removed: [], addresses_added: ["anywhere"], addresses_removed: [], seen_address: "198.51.100.7", seen_range: "198.51.100.7" };
const held = ["hosts:read", "hosts:annotate", "hosts:exec", "files:read"];

beforeEach(() => {
    vi.resetAllMocks();
    api.getAccessLevels.mockResolvedValue(LEVELS);
    api.getAccess.mockResolvedValue({ permissions: [{ slug: "hosts:exec", description: "Run commands.", held: true }] });
    api.listMyPermissions.mockResolvedValue(held);
    api.listProjects.mockResolvedValue([
        { id: "1", slug: "web", name: "Web" },
        { id: "2", slug: "shop", name: "Shop" },
    ]);
    api.checkAccess.mockResolvedValue(NOTHING);
    api.changeToken.mockResolvedValue({});
});

let router: ReturnType<typeof createMemoryRouter>;
const goTo = (to: string) => act(() => router.navigate(to));

function open(path: string) {
    router = createMemoryRouter(
        [
            { path: "/account/tokens", element: <div>the list</div> },
            { path: "/account/tokens/new", element: <TokenPage /> },
            { path: "/account/tokens/:tokenID", element: <TokenPage /> },
        ],
        { initialEntries: ["/account/tokens", path] },
    );
    renderWithQueryClient(<RouterProvider router={router} />);
    return userEvent.setup();
}

const row = (kind: string) => within(screen.getByRole("radiogroup", { name: kind }));

describe("a new token", () => {
    it("has nothing chosen, and is made from what is chosen in the form", async () => {
        const user = open("/account/tokens/new");
        await user.type(await screen.findByLabelText("Name"), "ci");
        expect(screen.getByRole("radio", { name: /Every project/ })).not.toBeChecked();
        expect(screen.getByRole("radio", { name: /Only chosen/ })).not.toBeChecked();
        expect(row("Hosts").getByRole("radio", { name: "None" })).toBeChecked();

        await user.click(screen.getByRole("radio", { name: /Only chosen/ }));
        await user.click(screen.getByRole("checkbox", { name: /Shop/ }));
        await user.click(row("Hosts").getByRole("radio", { name: "Change" }));
        expect(row("Files").getByRole("radio", { name: "Change" })).toBeDisabled();
        expect(screen.getByText("Works only in Shop")).toBeInTheDocument();
        expect(screen.queryByText("For the whole server")).toBeNull();

        const doc = { version: 1, kind: "token", name: "ci", projects: ["shop"], permissions: ["hosts:annotate", "hosts:read"], expires_in_days: 90 };
        const text = JSON.stringify(doc, null, 2);
        await waitFor(() => expect(api.checkAccess).toHaveBeenLastCalledWith(text, { kind: "token" }));
        api.createToken.mockResolvedValue({ token_id: "pat_a", token: "pat_a.SECRET", name: "ci", scopes: doc.permissions, expires_at: "2099-01-01T00:00:00Z" });
        const create = screen.getByRole("button", { name: "Issue token" });
        await waitFor(() => expect(create).toBeEnabled());
        await user.click(create);
        expect(api.createToken).toHaveBeenCalledWith(text);
        expect(await screen.findByText("pat_a.SECRET")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: /saved/i }));
        expect(await screen.findByText("the list")).toBeInTheDocument();
    });

    it("cannot be made with problems, and says what is missing", async () => {
        api.checkAccess.mockResolvedValue({
            ...NOTHING,
            problems: [
                { path: "/name", line: 4, code: "empty", value: "name", message: "" },
                { path: "", code: "missing", value: "projects", message: "" },
                { path: "/x", code: "of_the_future", message: "something new" },
            ],
        });
        open("/account/tokens/new");
        expect(await screen.findByText("Still missing: the name and the projects.")).toBeInTheDocument();
        expect(screen.getByText("something new")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Issue token" })).toBeDisabled();
    });

    it("keeps to the JSON while the form cannot show it", async () => {
        const user = open("/account/tokens/new");
        await screen.findByLabelText("Name");
        await user.click(screen.getByRole("tab", { name: "JSON" }));
        const text = await screen.findByLabelText("text");
        api.checkAccess.mockResolvedValue({ ...NOTHING, problems: [{ path: "/hosts", line: 1, code: "unknown_field", value: "hosts", message: "" }] });
        await user.clear(text);
        await user.click(text);
        await user.paste('{"version":1,"kind":"token","name":"ci","projects":"all","permissions":["files:*"],"hosts":{}}');
        expect(await screen.findByText("Correct 1 place first.")).toBeInTheDocument();
        await user.click(screen.getByRole("tab", { name: "Form" }));
        expect(screen.getByLabelText("text")).toBeInTheDocument();
        expect(screen.getByText(/files:\* is saved as the 3 permissions/)).toBeInTheDocument();

        api.checkAccess.mockResolvedValue(NOTHING);
        await user.clear(text);
        await user.click(text);
        await user.paste('{"version":1,"kind":"token","name":"ci","projects":"all","permissions":["files:*"]}');
        await user.click(screen.getByRole("tab", { name: "Form" }));
        expect(await screen.findByLabelText("Name")).toHaveValue("ci");
        expect(row("Files").getByRole("radio", { name: "Change" })).toBeChecked();
        expect(screen.getByRole("group", { name: "For the whole server" })).toBeInTheDocument();
    });
});

describe("addresses", () => {
    it("offers the network of an address that changes in it", async () => {
        api.checkAccess.mockResolvedValue({ ...NOTHING, seen_address: "2001:db8::7", seen_range: "2001:db8::/64" });
        const user = open("/account/tokens/new");
        await user.click(await screen.findByRole("radio", { name: "Only from these addresses" }));
        expect(await screen.findByText(/sees you at 2001:db8::7\./)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Add 2001:db8::/64" }));
        expect(screen.getByLabelText("Addresses and ranges, one per line")).toHaveValue("2001:db8::/64");
        expect(screen.queryByRole("button", { name: /^Add/ })).toBeNull();
    });

    it("are typed one per line, with the user's own at hand", async () => {
        const user = open("/account/tokens/new");
        await screen.findByLabelText("Name");
        const sent = () => JSON.parse(api.checkAccess.mock.lastCall?.[0] as string).addresses;
        expect(row("Where it can be used from").getByRole("radio", { name: "Anywhere" })).toBeChecked();
        await waitFor(() => expect(api.checkAccess).toHaveBeenCalled());
        expect(sent()).toBeUndefined();
        await user.click(screen.getByRole("radio", { name: "Only from these addresses" }));
        await waitFor(() => expect(sent()).toEqual([]));
        const list = screen.getByLabelText("Addresses and ranges, one per line");
        await user.type(list, "203.0.113.0/24{Enter}");
        expect(list).toHaveValue("203.0.113.0/24\n");
        await screen.findByText("Works from any address");
        api.checkAccess.mockResolvedValue({ ...NOTHING, addresses_added: ["198.51.100.7", "203.0.113.0/24"] });
        await user.click(await screen.findByRole("button", { name: "Add 198.51.100.7" }));
        expect(list).toHaveValue("203.0.113.0/24\n198.51.100.7");
        expect(screen.queryByRole("button", { name: "Add 198.51.100.7" })).toBeNull();
        // As the server read them.
        expect(await screen.findByText("Works only from 198.51.100.7 and 203.0.113.0/24")).toBeInTheDocument();
        await waitFor(() => expect(sent()).toEqual(["203.0.113.0/24", "198.51.100.7"]));
        // Taking the limit off keeps what was typed at hand.
        await user.click(screen.getByRole("radio", { name: "Anywhere" }));
        await waitFor(() => expect(sent()).toBeUndefined());
        await user.click(screen.getByRole("radio", { name: "Only from these addresses" }));
        expect(screen.getByLabelText("Addresses and ranges, one per line")).toHaveValue("203.0.113.0/24\n198.51.100.7");
    });
});

it("cannot be made from a text that has no summary", async () => {
    const user = open("/account/tokens/new");
    await user.click(await screen.findByRole("tab", { name: "JSON" }));
    const text = await screen.findByLabelText("text");
    const paste = async (kind: string) => {
        await user.clear(text);
        await user.click(text);
        await user.paste(`{"version":1,"kind":"${kind}","name":"ci","projects":"all","permissions":["hosts:read"]}`);
        await waitFor(() => expect(api.checkAccess).toHaveBeenLastCalledWith(expect.stringContaining(`"kind":"${kind}"`), { kind: "token" }));
    };
    const create = screen.getByRole("button", { name: "Issue token" });
    await paste("token");
    await waitFor(() => expect(create).toBeEnabled());
    // The server has no problem with a role; this page cannot tell what it does.
    await paste("role");
    expect(await screen.findByText(/The form can only show JSON/)).toBeInTheDocument();
    expect(create).toBeDisabled();
});

it("tells two projects of one name apart", async () => {
    api.listProjects.mockResolvedValue([
        { id: "1", slug: "staging", name: "Staging" },
        { id: "2", slug: "prod-db", name: "Staging" },
    ]);
    const user = open("/account/tokens/new");
    await user.click(await screen.findByRole("radio", { name: /Only chosen/ }));
    await user.click(screen.getByRole("checkbox", { name: /prod-db/ }));
    expect(screen.getByText("Works only in Staging (prod-db)")).toBeInTheDocument();
});

describe("templates", () => {
    it("choose the permissions, only what the user holds", async () => {
        const user = open("/account/tokens/new");
        await user.type(await screen.findByLabelText("Name"), "ci");
        expect(row("Start from a template").getByRole("radio", { name: "Empty" })).toBeChecked();
        await user.click(row("Start from a template").getByRole("radio", { name: "Deploy files" }));
        expect(screen.getByLabelText("Name")).toHaveValue("ci");
        expect(row("Hosts").getByRole("radio", { name: "View" })).toBeChecked();
        expect(row("Files").getByRole("radio", { name: "View" })).toBeChecked();
        expect(screen.getByText("Without what your roles do not include: files:delete and files:write.")).toBeInTheDocument();
        expect(screen.getByRole("radio", { name: /Only chosen/ })).not.toBeChecked();
        // What is changed after is no template any more.
        await user.click(row("Hosts").getByRole("radio", { name: "None" }));
        for (const r of row("Start from a template").getAllByRole("radio")) expect(r).not.toBeChecked();
    });
});

describe("a link", () => {
    const link = (doc: object) =>
        `/account/tokens/new#${encodeURIComponent(JSON.stringify({ version: 1, kind: "token", name: "ci", permissions: ["hosts:read"], ...doc }))}`;

    it("fills in the form, says so, chooses no projects and saves nothing", async () => {
        const user = open(link({ projects: "all", permissions: ["hosts:exec", "hosts:read"], expires_in_days: 7 }));
        expect(await screen.findByText("A link filled in this form")).toBeInTheDocument();
        expect(screen.getByLabelText("Name")).toHaveValue("ci");
        expect(screen.getByRole("checkbox", { name: /Run commands/ })).toBeChecked();
        expect(screen.getByRole("radio", { name: /Every project/ })).not.toBeChecked();
        expect(screen.getByRole("radio", { name: /Only chosen/ })).not.toBeChecked();
        await waitFor(() => expect(api.checkAccess).toHaveBeenCalled());
        expect(api.checkAccess.mock.lastCall?.[0]).not.toContain("projects");
        expect(api.createToken).not.toHaveBeenCalled();
        // Still there in the other view.
        await user.click(screen.getByRole("tab", { name: "JSON" }));
        expect(screen.getByText("A link filled in this form")).toBeInTheDocument();
    });

    // Whoever opens it did not choose them.
    it("never ticks a permission for the whole server, and names it", async () => {
        open(link({ permissions: ["admin:users", "hosts:read"] }));
        expect(await screen.findByText(/asks for permissions for the whole server: admin:users\./)).toBeInTheDocument();
        await waitFor(() => expect(api.checkAccess).toHaveBeenCalled());
        expect(api.checkAccess.mock.lastCall?.[0]).toContain("hosts:read");
        expect(api.checkAccess.mock.lastCall?.[0]).not.toContain("admin:users");
    });

    it("does not take away the secret that is shown", async () => {
        api.createToken.mockResolvedValue({ token: "the-secret", name: "ci", scopes: ["hosts:read"], expires_at: "2099-01-01T00:00:00Z" });
        const user = open("/account/tokens/new");
        await user.type(await screen.findByLabelText("Name"), "ci");
        await user.click(screen.getByRole("radio", { name: /Every project/ }));
        await user.click(row("Hosts").getByRole("radio", { name: "View" }));
        const save = screen.getByRole("button", { name: "Issue token" });
        await waitFor(() => expect(save).toBeEnabled());
        await user.click(save);
        expect(await screen.findByText("the-secret")).toBeInTheDocument();
        await goTo(link({}));
        expect(await screen.findByText(/shown only here, and only once/)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Cancel" }));
        expect(screen.getByText("the-secret")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: /saved/i }));
        expect(await screen.findByText("the list")).toBeInTheDocument();
    });

    it("fills in nothing if it has something unknown", async () => {
        open(link({ hosts: { tags: ["web"] } }));
        expect(await screen.findByText(/nothing was filled in/)).toBeInTheDocument();
        expect(screen.getByLabelText("Name")).toHaveValue("");
        expect(row("Hosts").getByRole("radio", { name: "None" })).toBeChecked();
    });
});

describe("leaving", () => {
    it("asks when changes would be lost, also for Back", async () => {
        const user = open("/account/tokens/new");
        await user.type(await screen.findByLabelText("Name"), "ci");
        for (const leave of [() => goTo("/account/tokens"), () => act(() => router.navigate(-1))]) {
            await leave();
            expect(await screen.findByText("Leave this page?")).toBeInTheDocument();
            await user.click(screen.getByRole("button", { name: "Cancel" }));
            expect(screen.getByLabelText("Name")).toHaveValue("ci");
        }
        await goTo("/account/tokens");
        await user.click(await screen.findByRole("button", { name: "Leave" }));
        expect(await screen.findByText("the list")).toBeInTheDocument();
    });

    it("does not ask without changes", async () => {
        open("/account/tokens/new");
        await screen.findByLabelText("Name");
        await goTo("/account/tokens");
        expect(await screen.findByText("the list")).toBeInTheDocument();
    });
});

it("makes one token for two clicks at once", async () => {
    const user = open("/account/tokens/new");
    await user.type(await screen.findByLabelText("Name"), "ci");
    const create = screen.getByRole<HTMLButtonElement>("button", { name: "Issue token" });
    await waitFor(() => expect(create).toBeEnabled());
    api.createToken.mockRejectedValue(new Error("no"));
    await act(async () => {
        create.click();
        create.click();
        await Promise.resolve();
    });
    expect(api.createToken).toHaveBeenCalledTimes(1);
    // The focus goes to the message, which is gone with the next change.
    expect((await screen.findByText("No")).closest("[tabindex]")).toHaveFocus();
    await user.type(screen.getByLabelText("Name"), "2");
    expect(screen.queryByText("No")).toBeNull();
});

it("opens the form only when the server has read the text", async () => {
    const user = open("/account/tokens/new");
    await user.click(await screen.findByRole("tab", { name: "JSON" }));
    const text = await screen.findByLabelText("text");
    api.checkAccess.mockResolvedValue({ ...NOTHING, problems: [{ path: "/name", line: 1, code: "duplicate_field", value: "name", message: "" }] });
    await user.clear(text);
    await user.click(text);
    await user.paste('{"version":1,"kind":"token","name":"a","name":"b","projects":"all","permissions":["hosts:read"]}');
    await user.click(screen.getByRole("tab", { name: "Form" }));
    expect(screen.getByLabelText("text")).toBeInTheDocument();
    expect(await screen.findByText("Correct 1 place first.")).toBeInTheDocument();
    expect(screen.getByLabelText("text")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Tidy up" })).toBeDisabled();
});

describe("changing a token", () => {
    const document = { version: 1, kind: "token", name: "deploy", projects: ["gone", "web"], permissions: ["hosts:read"] };

    beforeEach(() => {
        api.getTokenDocument.mockResolvedValue({ value: { name: "deploy", expires_at: "2099-01-01T00:00:00Z", document }, etag: '"1"' });
    });

    it("says what it used and lacked, and takes off what it never used", async () => {
        const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toISOString();
        const permissions = ["files:read", "hosts:annotate", "hosts:read"];
        const permission_use = {
            since: ago(40),
            permissions: [
                { permission: "hosts:exec", refused_at: ago(1), refused: 4 },
                { permission: "hosts:read", used_at: ago(0), refused_at: ago(2), refused: 9 },
            ],
        };
        const answer = (since: string) => ({ value: { name: "deploy", expires_at: "2099-01-01T00:00:00Z", document: { ...document, permissions }, scopes_enforced: true, permission_use: { ...permission_use, since } }, etag: '"1"' });
        api.getTokenDocument.mockResolvedValue(answer(ago(40)));
        const user = open("/account/tokens/pat_a");
        const lines = within(await screen.findByRole("list", { name: "What it uses" })).getAllByRole("listitem");
        expect(lines.map((l) => l.textContent)).toEqual([
            expect.stringMatching(/^Run commands hosts:execRefused 4 times, last .*The token does not have it$/),
            expect.stringMatching(/files:readNever used$/),
            expect.stringMatching(/hosts:annotateNever used$/),
            expect.stringMatching(/hosts:readUsed [^9]*$/),
        ]);
        expect(screen.getByText("It never used 2 of its permissions.")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Take them off" }));
        expect(screen.queryByText(/It never used/)).toBeNull();
        await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeEnabled());
        await user.click(screen.getByRole("button", { name: "Save" }));
        const saved = JSON.parse(api.changeToken.mock.calls[0]![1] as string) as { permissions: string[] };
        expect(saved.permissions).toEqual(["hosts:read"]);
    });

    it("gets a new secret, and the old one can be ended", async () => {
        const until = new Date(Date.now() + 86_000_000).toISOString();
        api.newSecret.mockResolvedValue({ token_id: "pat_a", token: "pat_a.second", name: "deploy", scopes: ["hosts:read"], expires_at: "2099-01-01T00:00:00Z", old_secret: { until } });
        const user = open("/account/tokens/pat_a");
        await user.click(await screen.findByRole("button", { name: "New secret" }));
        expect(screen.getByRole("radio", { name: "24 hours" })).toBeChecked();
        await user.click(screen.getByRole("radio", { name: "7 days" }));
        await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "New secret" }));
        expect(api.newSecret).toHaveBeenCalledWith("pat_a", 604800, null);
        expect(await screen.findByText("pat_a.second")).toBeInTheDocument();
        // It would be gone with the page.
        await goTo("/account/tokens");
        await user.click(await screen.findByRole("button", { name: "Cancel" }));
        await user.click(screen.getByRole("button", { name: /saved/i }));
        expect(screen.queryByText("pat_a.second")).toBeNull();

        expect(screen.getByText(/It was not used since the new one/)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "End the old secret" }));
        await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "End the old secret" }));
        expect(api.endOldSecret).toHaveBeenCalledWith("pat_a");
        await waitFor(() => expect(screen.queryByText(/The old secret works too/)).toBeNull());
        // The form is as it was.
        expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    });

    it("says that it ends soon, and offers a later end with a new secret", async () => {
        const soon = new Date(Date.now() + 5 * 86_400_000).toISOString();
        api.getTokenDocument.mockResolvedValue({ value: { name: "deploy", expires_at: soon, document, scopes_enforced: true }, etag: '"1"' });
        const later = new Date(Date.now() + 30 * 86_400_000).toISOString();
        api.newSecret.mockResolvedValue({ token_id: "pat_a", token: "pat_a.second", name: "deploy", scopes: ["hosts:read"], expires_at: later });
        const user = open("/account/tokens/pat_a");
        expect(await screen.findByText(/This token ends/)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "New secret" }));
        const days = screen.getByLabelText("Valid for (days)");
        expect(days).toHaveValue(90);
        const make = within(screen.getByRole("alertdialog")).getByRole("button", { name: "New secret" });
        await user.clear(days);
        expect(make).toBeDisabled();
        await user.type(days, "30");
        await user.click(make);
        expect(api.newSecret).toHaveBeenCalledWith("pat_a", 86400, 30);
        await user.click(await screen.findByRole("button", { name: /saved/i }));
        expect(screen.queryByText(/This token ends/)).toBeNull();
        // The next time, the new end is kept.
        await user.click(screen.getByRole("button", { name: "New secret" }));
        expect(screen.getByRole("radio", { name: /As now/ })).toBeChecked();
    });

    it("keeps the end of an older token, and says why", async () => {
        const soon = new Date(Date.now() + 5 * 86_400_000).toISOString();
        api.getTokenDocument.mockResolvedValue({ value: { name: "deploy", expires_at: soon, document, scopes_enforced: false }, etag: '"1"' });
        api.newSecret.mockResolvedValue({ token_id: "pat_a", token: "pat_a.second", name: "deploy", scopes: ["hosts:read"], expires_at: soon });
        const user = open("/account/tokens/pat_a");
        expect(await screen.findByText(/Save its permissions once/)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "New secret" }));
        expect(screen.getByText(/It is an older token that can do more/)).toBeInTheDocument();
        expect(screen.queryByRole("radio", { name: "Another end" })).toBeNull();
        await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "New secret" }));
        expect(api.newSecret).toHaveBeenCalledWith("pat_a", 86400, null);
    });

    it("saves an older token without a change, so that its permissions count", async () => {
        api.getTokenDocument.mockResolvedValue({ value: { name: "deploy", expires_at: "2099-01-01T00:00:00Z", document, scopes_enforced: false }, etag: '"1"' });
        api.checkAccess.mockResolvedValue({ ...NOTHING, warnings: [{ path: "/permissions", code: "scopes_bind", message: "" }] });
        const user = open("/account/tokens/pat_a");
        await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeEnabled());
        await user.click(screen.getByRole("button", { name: "Save" }));
        expect(api.changeToken).toHaveBeenCalledTimes(1);
    });

    it("advises nothing before it has watched long enough", async () => {
        const permission_use = { since: new Date().toISOString(), permissions: [{ permission: "hosts:read", used_at: new Date().toISOString(), refused: 0 }] };
        api.getTokenDocument.mockResolvedValue({
            value: { name: "deploy", expires_at: "2099-01-01T00:00:00Z", document: { ...document, permissions: ["files:read", "hosts:read"] }, scopes_enforced: true, permission_use },
            etag: '"1"',
        });
        open("/account/tokens/pat_a");
        expect(await screen.findByText("Never used")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: /Take/ })).toBeNull();
    });

    it("shows what changes, and what the server warns of", async () => {
        api.checkAccess.mockResolvedValue({
            ...NOTHING,
            addresses_added: [],
            added: ["hosts:exec"],
            projects_removed: ["web"],
            warnings: [
                { path: "/permissions", code: "scopes_bind", message: "" },
                { path: "/projects/1", code: "not_there", value: "hosts:exec", message: "" },
            ],
        });
        const user = open("/account/tokens/pat_a");
        expect(await screen.findByText("Nothing yet.")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
        expect(screen.queryByLabelText("Valid for (days)")).toBeNull();
        expect(screen.queryByText("Start from a template")).toBeNull();
        // A project the user is no longer in can be taken away.
        expect(screen.getByRole("checkbox", { name: /gone/ })).toBeChecked();

        await user.click(screen.getByRole("checkbox", { name: /Run commands/ }));
        expect(await screen.findByText("Project Web")).toBeInTheDocument();
        expect(screen.getByLabelText("Added")).toBeInTheDocument();
        expect(screen.getByText(/This is an older token/)).toBeInTheDocument();
        expect(screen.getByText(/In Web the token can do less/)).toBeInTheDocument();
        expect(screen.getByText(/often as root/)).toBeInTheDocument();
        const save = screen.getByRole("button", { name: "Save" });
        await waitFor(() => expect(save).toBeEnabled());
        await user.click(save);
        expect(api.changeToken).toHaveBeenCalledWith("pat_a", expect.stringContaining('"hosts:exec"'), '"1"');
        expect(await screen.findByText("the list")).toBeInTheDocument();
    });

    it("offers the state of now when somebody else has saved", async () => {
        api.changeToken.mockRejectedValue(new ApiError(409, '{"error":"x","code":"changed_meanwhile"}'));
        const user = open("/account/tokens/pat_a");
        await user.type(await screen.findByLabelText("Name"), "2");
        const save = screen.getByRole("button", { name: "Save" });
        await waitFor(() => expect(save).toBeEnabled());
        await user.click(save);
        expect(await screen.findByText("Somebody saved it after you opened it.")).toBeInTheDocument();
        api.getTokenDocument.mockRejectedValue(new ApiError(409, '{"error":"x","code":"conflict"}'));
        await user.click(screen.getByRole("button", { name: "Load again" }));
        expect(await screen.findByText(/This token is revoked or expired/)).toBeInTheDocument();
        await user.click(save);
        await screen.findByText("Somebody saved it after you opened it.");
        api.getTokenDocument.mockResolvedValue({ value: { name: "new", expires_at: "2099-01-01T00:00:00Z", document: { ...document, name: "new" } }, etag: '"2"' });
        await user.click(screen.getByRole("button", { name: "Load again" }));
        await waitFor(() => expect(screen.getByLabelText("Name")).toHaveValue("new"));
    });
});
