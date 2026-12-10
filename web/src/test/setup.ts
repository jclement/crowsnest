// Vitest setup: jest-dom matchers, and a clean DOM and tab (the kept drafts) between tests.
import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";
import { resetDraftsForTests } from "../lib/drafts";

afterEach(() => {
  cleanup();
  resetDraftsForTests();
  globalThis.sessionStorage?.clear();
});
