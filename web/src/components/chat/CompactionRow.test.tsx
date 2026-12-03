import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Message } from "../../lib/conversation";
import { MessageItem } from "./MessageItem";

const compaction: Message = {
  id: "b1",
  index: 4,
  seq: 9,
  kind: "compaction",
  at: "2026-12-01T10:00:00Z",
  compaction: {
    trigger: "manual",
    pre_tokens: 104_489,
    post_tokens: 40_554,
    command: "/compact Keep: every open job",
    output: "Compacted (ctrl+o to see full summary)",
    summary: "This session is being continued from a previous conversation. Summary: work on j_1.",
  },
};

describe("CompactionRow", () => {
  it("is one collapsed line, with the summary, command and output behind it", async () => {
    render(<MessageItem message={compaction} />);
    const row = screen.getByRole("note", { name: "Compaction" });
    const toggle = screen.getByRole("button", { name: /Compacted · manual · 104k → 41k tokens/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(row).not.toHaveTextContent("Summary: work on j_1.");
    expect(row).not.toHaveTextContent("/compact Keep");

    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(row).toHaveTextContent("Summary: work on j_1.");
    expect(row).toHaveTextContent("/compact Keep: every open job");
    expect(row).toHaveTextContent("Compacted (ctrl+o to see full summary)");
  });

  it("says a failed /compact failed", () => {
    render(<MessageItem message={{ ...compaction, compaction: { command: "/compact", output: "Error during compaction: API Error" } }} />);
    expect(screen.getByRole("button", { name: /Compaction failed/ })).toBeInTheDocument();
  });
});
