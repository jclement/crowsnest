// Vitest setup: jest-dom matchers, and a clean DOM and tab (the kept job draft) between tests.
import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

afterEach(() => {
  cleanup();
  globalThis.sessionStorage?.clear();
});
