import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { HeldForYouCard, HeldForYouLines } from "./HeldForYou";

const held = {
  why: "The reviewer still objects after 2 rounds: missing tests. Its findings are on the Review tab.",
  choices: [
    { label: "Message the builder", does: "Type what to do about the findings; the job runs again." },
    { label: "Discard", does: "Delete the branch and its commits and remove the worktree. This cannot be undone." },
  ],
};

describe("HeldForYou (j_114)", () => {
  it("the job page says why it waits for you and what each choice does", () => {
    render(<HeldForYouCard held={held} />);
    const card = screen.getByRole("region", { name: "Waiting for you" });
    expect(card).toHaveTextContent("still objects after 2 rounds");
    const choices = within(card).getByRole("list", { name: "Your choices" });
    expect(within(choices).getAllByRole("listitem")).toHaveLength(2);
    expect(choices).toHaveTextContent("Discard: Delete the branch and its commits");
  });

  it("says nothing when the job does not wait for you", () => {
    const { container } = render(<HeldForYouCard held={null} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("the tray's compact lines carry the same words", () => {
    render(<HeldForYouLines held={held} />);
    expect(screen.getByTestId("held-for-you")).toHaveTextContent("Message the builder: Type what to do");
  });
});
