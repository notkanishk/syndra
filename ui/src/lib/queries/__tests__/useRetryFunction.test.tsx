// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { readNow } from "@/test-utils/wire";

const calls: { path: string; init?: { method?: string; body?: unknown } }[] = [];
let reads = 0;
/** How many health reads had begun when the POST went out. */
let posted = -1;
vi.mock("@/lib/api-client", () => ({
  request: vi.fn(async (path: string, init?: { method?: string; body?: unknown }) => {
    calls.push({ path, init });
    if (path.endsWith("/health")) {
      reads += 1;
      // The second read is slow: the press must still wait for it.
      if (reads > 1) await new Promise((r) => setTimeout(r, 20));
      return { read: readNow(), product: "TrueNAS", waiting_removals: reads };
    }
    posted = reads;
    return { ending: "took", narrowed: false, subject: "s1" };
  }),
}));

import { useRetryFunction, useTargetHealth, type TargetHealthReply } from "@/lib/queries/useTargets";

/** Slice 9j.5: Try again's real hook, with only the network stubbed. */
describe("useRetryFunction", () => {
  it("posts the pressed record with the yes, and resolves only once the health has been read again", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: { children: React.ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => ({ health: useTargetHealth("truenas"), retry: useRetryFunction("truenas") }), { wrapper });
    await waitFor(() => expect(result.current.health.data).toBeDefined());

    const reply = await result.current.retry.mutateAsync({ fn: "user.update", subject: "s1", seenAt: "2026-12-27T08:35:00Z" });

    expect(reply.ending).toBe("took");
    const post = calls.find((c) => c.init?.method === "POST")!;
    expect(post.path).toBe("/targets/truenas/functions/user.update/retry");
    expect(post.init?.body).toEqual({ subject: "s1", seen_at: "2026-12-27T08:35:00Z", confirmed: true });
    // Awaited: the read after the press is already in the cache when the press resolves.
    // (The write's invalidation begins a read that the hook's own fresh one replaces.)
    expect(reads).toBeGreaterThan(posted);
    expect(client.getQueryData<TargetHealthReply>(["targets", "truenas", "health"])?.waiting_removals).toBe(reads);
  });

  it("reads the health afresh after the press, never settling on a poll begun before it", async () => {
    reads = 0;
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: { children: React.ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result } = renderHook(() => ({ health: useTargetHealth("truenas"), retry: useRetryFunction("truenas") }), { wrapper });
    await waitFor(() => expect(result.current.health.data).toBeDefined());
    // The hook's own read is what makes it fresh, whatever the write's invalidation refetches.
    client.invalidateQueries = async () => {};
    // A poll in flight as the press goes out.
    void client.refetchQueries({ queryKey: ["targets", "truenas", "health"] });
    const pressedAt = Date.now();
    await result.current.retry.mutateAsync({ fn: "user.update", subject: "s1", seenAt: "2026-12-27T08:35:00Z" });
    // The read the press resolved on began after the POST, and its data is the one in the cache.
    expect(reads).toBeGreaterThan(posted);
    expect(client.getQueryData<TargetHealthReply>(["targets", "truenas", "health"])?.waiting_removals).toBe(reads);
    expect(client.getQueryState(["targets", "truenas", "health"])!.dataUpdatedAt).toBeGreaterThanOrEqual(pressedAt);
  });
});
