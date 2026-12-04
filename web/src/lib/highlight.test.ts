import { describe, expect, it } from "vitest";
import { isHighlightColor, ringedIcon, textOn } from "./highlight";

describe("highlight colour", () => {
  it("accepts #rrggbb only", () => {
    expect(isHighlightColor("#e5484d")).toBe(true);
    expect(isHighlightColor("")).toBe(false);
    expect(isHighlightColor(undefined)).toBe(false);
    expect(isHighlightColor("red")).toBe(false);
    expect(isHighlightColor("#fff")).toBe(false);
  });

  it("picks the text colour that reads on it", () => {
    expect(textOn("#ffd60a")).toBe("#000000");
    expect(textOn("#ffffff")).toBe("#000000");
    expect(textOn("#1d4ed8")).toBe("#ffffff");
    expect(textOn("#000000")).toBe("#ffffff");
  });

  it("rings the mark in the colour", () => {
    expect(ringedIcon("#e5484d")).toContain('fill="#e5484d"');
  });
});
