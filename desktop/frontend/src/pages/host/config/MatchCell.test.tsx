import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import MatchCell from "./MatchCell";

describe("MatchCell", () => {
    it.each(["DB_PASSWORD=****", "mysql -u shop -p[redacted] shop", "mode=0644"])("shows %s", (value) => {
        render(<MatchCell value={value} />);
        expect(screen.getByText(value)).toBeInTheDocument();
    });

    it("hides a value without a mask", () => {
        render(<MatchCell value="mysql -phunter2" />);
        expect(screen.getByText("<redacted>")).toBeInTheDocument();
        expect(screen.queryByText(/hunter2/)).toBeNull();
    });
});
