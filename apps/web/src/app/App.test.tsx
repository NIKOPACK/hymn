import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { App } from "./App.tsx";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("App progressive shell", () => {
  it("renders exactly 2 primary navigation buttons plus settings", () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({ status: "ok", version: "0.1.0-test", db: "disabled" }),
            {
              status: 200,
              headers: { "Content-Type": "application/json" },
            },
          ),
        ),
      ),
    );

    render(<App />);

    const nav = screen.getByRole("complementary", { name: "Primary navigation" });
    const buttons = nav.querySelectorAll("button");
    expect(buttons).toHaveLength(3);
    expect(screen.getByRole("button", { name: "My Desk" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Branch Arena" })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Capability Blocks Settings" }),
    ).toBeTruthy();
  });
});
