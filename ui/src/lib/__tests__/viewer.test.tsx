// @vitest-environment jsdom
import { render, renderHook, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { revealPanel } from "@/lib/motion";
import { useViewer, ViewerProvider } from "@/lib/viewer";

describe("who is looking", () => {
  it("is an operator or a member, from the session", () => {
    const wrap = (isOperator: boolean) =>
      function Wrap({ children }: { children: React.ReactNode }) {
        return (
          <ViewerProvider isOperator={isOperator} selfId="u1">
            {children}
          </ViewerProvider>
        );
      };
    expect(renderHook(useViewer, { wrapper: wrap(true) }).result.current).toEqual({ audience: "operator", isOperator: true, selfId: "u1" });
    expect(renderHook(useViewer, { wrapper: wrap(false) }).result.current).toEqual({ audience: "member", isOperator: false, selfId: "u1" });
  });
});

describe("revealing a panel", () => {
  // Every caller (the reach card's Open Maintenance) gets it: after the glide, focus goes to the
  // panel, which takes tabindex -1 when it is not focusable by itself.
  it("moves focus to the panel", async () => {
    render(<section id="panel">the panel</section>);
    revealPanel("panel");
    await waitFor(() => expect(document.activeElement).toBe(screen.getByText("the panel")));
    expect(screen.getByText("the panel")).toHaveAttribute("tabindex", "-1");
  });
});
