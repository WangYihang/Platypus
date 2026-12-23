import { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";

import { useKeepRow } from "@/components/useKeepRow";

const nothing = () => {};

function List({ rows, onDone }: { rows: readonly string[]; onDone: (row: string) => void }) {
    const keep = useKeepRow("list", rows, nothing);
    return (
        <table>
            <tbody {...keep}>
                {rows.map((r) => (
                    <tr key={r}>
                        <td>
                            <a href="/">{r}</a>
                            <button onClick={() => onDone(r)}>Done {r}</button>
                        </td>
                    </tr>
                ))}
            </tbody>
        </table>
    );
}

it("gives the keyboard to the row that takes the place of one that goes away", async () => {
    function Page() {
        const [rows, setRows] = useState(["a", "b", "c"]);
        // A new table each time, as after acknowledging alerts.
        return <List key={rows.length} rows={rows} onDone={(r) => setRows(rows.filter((o) => o !== r))} />;
    }
    render(<Page />);
    screen.getByRole("button", { name: "Done b" }).focus();
    await userEvent.keyboard("{Enter}");
    expect(screen.getByRole("button", { name: "Done c" })).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    expect(screen.getByRole("button", { name: "Done a" })).toHaveFocus();
});
