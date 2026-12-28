// @vitest-environment jsdom
import { QueryClient, QueryClientProvider, useQueryClient } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { TargetOverview } from "@/components/targets/TargetOverview";
import { ApiError } from "@/lib/api-client";
import { UiViewProvider } from "@/lib/ui-view";
import type { RetryReply, TargetHealthWire, TargetSummary, VersionFunction } from "@/lib/queries/useTargets";
import { readNow } from "@/test-utils/wire";

import held from "../../../../../addons/contract/v2/fixtures/health_held.json";

/**
 * Slice 9j.5, option A: a function the add-on stopped after it misbehaved in use. The reason, the step and
 * Try again sit in the one Notice; the question opens on its own line under the button; the answer lands
 * beside it, or in the seat once nothing stands. Read from the contract's own fixture (`health_held.json`).
 */

const RHEA = "289471021834760197"; // the function's own record
const BIANCA = "289471021834760198"; // narrowed to her account
const NAMES: Record<string, string> = { [RHEA]: "Rhea Ripley", [BIANCA]: "Bianca Belair" };
vi.mock("@/lib/queries/useNameResolver", () => {
  const miss = { value: undefined, resolved: true };
  return {
    useNameResolver: () => ({
      resolveUser: (id: string) => (NAMES[id] ? { value: { display_name: NAMES[id] }, resolved: true } : miss),
      resolveProject: () => miss,
      resolveRole: () => miss,
      resolveBundle: () => miss,
    }),
  };
});

const state = {
  health: {} as TargetHealthWire,
  /** What the health reads once Try again's answer is in (the hook awaits that read). */
  after: undefined as TargetHealthWire | undefined,
  answer: undefined as RetryReply | Error | undefined,
  sent: [] as unknown[],
  /** Resolved to let the send answer; a test that holds it sees the send in flight. */
  hold: Promise.resolve() as Promise<void>,
  /** The page's reads, told when the health changes, as a refetch tells them. */
  listeners: new Set<() => void>(),
  /** The read Try again waits on fails: the cache keeps the read from before the press. */
  refetchFails: false,
};

vi.mock("@/lib/queries/useTargetSystemHealth", () => ({
  useTargetSystemHealth: () => ({ data: { state: "now", data: { alerts: [], pools: [], services: [] }, takenAt: new Date().toISOString() }, isLoading: false, isError: false, dataUpdatedAt: Date.now() }),
}));

const roster = [
  { target: "truenas", name: "Ringside NAS", name_from: "operator", registered: true, auth_mode: "derived", callable: true, operations: [], circuit_open: false, project: { id: "p1", name: "Network storage" } },
] as unknown as TargetSummary[];

vi.mock("@/lib/queries/useTargets", async () => {
  const actual = await vi.importActual<typeof import("@/lib/queries/useTargets")>("@/lib/queries/useTargets");
  const { asRead } = await import("@/test-utils/wire");
  const { useState, useSyncExternalStore } = await import("react");
  const subscribe = (l: () => void) => (state.listeners.add(l), () => void state.listeners.delete(l));
  const inert = () => ({ mutate: vi.fn(), mutateAsync: vi.fn(), isPending: false, error: null, data: undefined, reset: vi.fn() });
  return {
    ...actual,
    useTargets: () => ({ data: roster, isLoading: false, error: null }),
    useTargetHealth: () => {
      const health = useSyncExternalStore(subscribe, () => state.health);
      const [data, setData] = useState(() => ({ of: health, reply: actual.healthReplyOf({ read: readNow(), ...health }) }));
      if (data.of !== health) setData({ of: health, reply: actual.healthReplyOf({ read: readNow(), ...health }) });
      return { data: data.reply, isLoading: false, error: null };
    },
    useTargetHealthAgain: () => ({ pending: false, error: null, errorAt: undefined, press: vi.fn() }),
    // As the real hook: the answer, then the health read it awaits (in the query cache first, the page's
    // render after), then the press resolves.
    useRetryFunction: () => {
      const [isPending, setPending] = useState(false);
      const client = useQueryClient();
      return {
        isPending,
        mutateAsync: async (input: unknown) => {
          state.sent.push(input);
          setPending(true);
          await state.hold;
          // A failed refetch leaves the read from before the press in the cache, with its own older time.
          if (state.refetchFails) client.setQueryData(["targets", "truenas", "health"], actual.healthReplyOf({ read: readNow(), ...state.health }), { updatedAt: Date.now() - 60_000 });
          else {
            if (state.after) state.health = state.after;
            client.setQueryData(["targets", "truenas", "health"], actual.healthReplyOf({ read: readNow(), ...state.health }));
            state.listeners.forEach((l) => l());
          }
          setPending(false);
          if (state.answer instanceof Error) throw state.answer;
          return state.answer;
        },
      };
    },
    useTargetInventory: () => ({ data: asRead({ target: "truenas", bound: 0, unmanaged: [] }), isLoading: false, error: null, refetch: vi.fn() }),
    useMergeFindings: () => ({ data: [], isLoading: false, error: null }),
    useUnconfirmedOperations: () => ({ data: [], isLoading: false, error: null }),
    useSetLifecycle: inert,
    useTargetHomes: () => ({ data: asRead({ accounts: [] }), isLoading: false, error: null }),
    useTargetSettings: () => ({ data: asRead({ settings: [] }), isLoading: false, error: null, refetch: vi.fn() }),
    useReconcileTarget: inert,
    useReleaseBinding: inert,
    useAdoptAccount: inert,
    useResolveLogFinding: inert,
  };
});
vi.mock("@/components/targets/MergeFindings", () => ({ MergeFindings: () => null }));
vi.mock("@/components/targets/DormantAccounts", () => ({ DormantAccounts: () => null }));
vi.mock("@/components/targets/PeopleOnTarget", () => ({ PeopleOnTarget: () => null }));

type Observed = NonNullable<VersionFunction["observed"]>[number];
const held_ = held as unknown as TargetHealthWire;
const update = held_.version_check!.functions![0];
const [ownRec, narrowRec] = update.observed!;
/** A changed function's own detail, local: the contract's fixture carries none (PR 301's `health_held.json`). */
const CHANGED_DETAIL = "smb: was boolean, now string";
/**
 * The fixture with `user.update`'s records replaced, under the contract split (owner, 28 Dec 2026): the
 * verdict is the schema's own (`unchanged` unless `verdict` says otherwise), `observed` alone says stopped,
 * and the check's `state` is `changed` exactly when a verdict is.
 */
function withRecords(observed: Observed[] | undefined, more: Partial<TargetHealthWire> = {}, verdict: VersionFunction["verdict"] = "unchanged"): TargetHealthWire {
  const own = observed?.some((r) => !r.narrowed);
  const fn = { ...update, observed, verdict, detail: verdict === "unchanged" ? undefined : CHANGED_DETAIL, holds: own ? update.holds : undefined };
  if (!observed) delete fn.observed;
  return {
    ...held_,
    version_check: { ...held_.version_check!, state: verdict === "unchanged" ? "unchanged" : "changed", functions: [fn, ...held_.version_check!.functions!.slice(1)] },
    ...more,
  };
}
/** The contract's fixture, read by the split's rule: both records stand, the function's shape unchanged. */
const fixture = withRecords(update.observed);

function renderTarget(view: "basic" | "advanced" = "basic") {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <UiViewProvider isOperator initialView={view}>
        <TargetOverview target="truenas" />
      </UiViewProvider>
    </QueryClientProvider>,
  );
}
const tryAgain = () => screen.queryAllByRole("button", { name: "Try again" });
const said = (name: string) => screen.getByText(name).closest("[data-stopped-record]")!.querySelector("[data-stopped-said]")!;

beforeEach(() => {
  state.health = fixture;
  state.after = undefined;
  state.answer = undefined;
  state.sent = [];
  state.hold = Promise.resolve();
  state.refetchFails = false;
});

/** A later poll: the page's health changes with no press. */
function poll(next: TargetHealthWire) {
  act(() => {
    state.health = next;
    state.listeners.forEach((l) => l());
  });
}
const send = async () => {
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Send one change" })));
};

describe("a stopped function's notice", () => {
  it("says the function's own record with its step, and lists it first, then each account's, each with its own Try again", () => {
    renderTarget();
    expect(screen.getByText("TrueNAS accepted a change twice and didn't make it.")).toBeTruthy();
    expect(screen.getByText("Syndra has stopped using that function, so it can't repeat this. Changes that need it wait unsent.")).toBeTruthy();
    expect(screen.getByText("Check Rhea Ripley's account in TrueNAS, then press its Try again.")).toBeTruthy();
    const records = [...document.querySelectorAll("[data-stopped-record]")];
    expect(records.map((r) => r.querySelector("[data-stopped-who]")?.textContent)).toEqual(["Rhea Ripley", "Bianca Belair"]);
    expect(within(records[0] as HTMLElement).getByText(ownRec.detail)).toBeTruthy();
    expect(within(records[1] as HTMLElement).getByText(narrowRec.detail)).toBeTruthy();
    expect(records.map((r) => within(r as HTMLElement).getAllByRole("button", { name: "Try again" }).length)).toEqual([1, 1]);
    expect(document.body.textContent).not.toContain(RHEA);
    // Not 9h's notice: a stopped function is not a changed one.
    expect(screen.queryByText(/changed (a function|\d+ functions|functions) Syndra uses/)).toBeNull();
  });

  it("never says Accepting changes while a function's own record halts the add-on, the check itself unchanged", () => {
    // Active, so only the halt can keep the reach card from saying it (the fixture is read only).
    state.health = withRecords([ownRec], { lifecycle: "active" } as Partial<TargetHealthWire>);
    renderTarget();
    expect(screen.queryByText(/Accepting changes/)).toBeNull();
    // An account's record alone never halts: the card says it accepts changes.
    cleanup();
    state.health = withRecords([narrowRec], { lifecycle: "active" } as Partial<TargetHealthWire>);
    renderTarget();
    expect(screen.getByText(/Accepting changes/)).toBeTruthy();
  });

  it("says one account's own record without claiming the function works for anyone else", () => {
    state.health = withRecords([narrowRec]);
    renderTarget();
    expect(screen.getByText("TrueNAS isn't making a change for Bianca Belair.")).toBeTruthy();
    expect(screen.getByText("Check that account in TrueNAS, then press Try again.")).toBeTruthy();
  });

  it("says several accounts' records as a count", () => {
    state.health = withRecords([narrowRec, { ...ownRec, narrowed: true }]);
    renderTarget();
    expect(screen.getByText("TrueNAS isn't making a change for 2 accounts.")).toBeTruthy();
    expect(screen.getByText("Check each account in TrueNAS, then press its Try again.")).toBeTruthy();
  });

  it("leads with the people when revocations wait, and is danger", () => {
    state.health = withRecords([ownRec], { waiting_removals: 3 });
    renderTarget();
    const title = screen.getByText("3 people whose access was revoked still have it on Ringside NAS.");
    expect(title.closest("[data-notice]")?.className).toMatch(/danger/);
    expect(screen.getByText(/their revocations wait unsent\. They are listed under Unfinished revocations\.$/)).toBeTruthy();
    expect(screen.getAllByText(/whose access was revoked/)).toHaveLength(1);
  });

  it("gives a function whose shape changed and that nothing stopped no Try again, and keeps 9h's notice for it", () => {
    state.health = withRecords(undefined, {
      version_check: { ...fixture.version_check!, state: "changed", functions: [{ name: "user.update", effect: "write", verdict: "changed", detail: "smb: was boolean, now string" }] },
    });
    renderTarget();
    expect(tryAgain()).toHaveLength(0);
    expect(screen.getByText("TrueNAS 26.04.0 changed a function Syndra uses.")).toBeTruthy();
  });

  it("says a function both changed and stopped in 9j's notice alone, its Try again off until the add-on is updated", () => {
    state.health = withRecords([ownRec, narrowRec], {}, "changed");
    renderTarget();
    expect(screen.getByText("Syndra has stopped using that function, so it can't repeat this. Changes that need it wait unsent. TrueNAS 26.04.0 changed that function too.")).toBeTruthy();
    expect(screen.getByText("Update the add-on, then press its Try again.")).toBeTruthy();
    // One notice per function: 9h's does not count it.
    expect(screen.queryByText(/changed (a function|\d+ functions|functions) Syndra uses/)).toBeNull();
    // The add-on refuses Try again on a changed function, for the function's own record and an account's alike.
    const buttons = tryAgain();
    expect(buttons).toHaveLength(2);
    for (const b of buttons) {
      expect(b.getAttribute("aria-disabled")).toBe("true");
      fireEvent.click(b);
      expect(b.getAttribute("aria-expanded")).toBe("false");
    }
    expect(screen.getAllByText("Update the add-on first; then Try again works.")).toHaveLength(2);
  });

  it("hands the people to 9j's notice when the only changed function is stopped, so they are still said", () => {
    state.health = withRecords([ownRec], { waiting_removals: 2 }, "changed");
    renderTarget();
    const title = screen.getByText("2 people whose access was revoked still have it on Ringside NAS.");
    expect(title.closest("[data-notice]")?.className).toMatch(/danger/);
    expect(screen.getAllByText(/whose access was revoked/)).toHaveLength(1);
  });

  it("says a stopped function whose shape did not change as stopped only: no update step, no 9h notice", () => {
    state.health = withRecords([ownRec]);
    renderTarget();
    expect(screen.queryByText(/Update the add-on/)).toBeNull();
    expect(screen.queryByText(/changed (a function|\d+ functions|functions) Syndra uses/)).toBeNull();
  });

  it("beside a changed function, 9h's notice counts only the ones nothing stopped, and never says everything else works", () => {
    state.health = withRecords([ownRec], {}, "changed");
    state.health.version_check!.functions!.push({ name: "audit.query", effect: "read", verdict: "missing" });
    renderTarget();
    expect(screen.getByText("TrueNAS 26.04.0 changed a function Syndra uses.")).toBeTruthy();
    expect(screen.getByText("Changes that need it wait unsent.")).toBeTruthy();
    expect(screen.queryByText(/Everything else works/)).toBeNull();
    expect(tryAgain()).toHaveLength(1);
  });
});

describe("Try again", () => {
  it("opens its question on its own line, and Not now closes it with focus back on the same Try again", async () => {
    state.health = withRecords([ownRec]);
    renderTarget();
    const button = tryAgain()[0];
    expect(button.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(button);
    expect(button.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText("Send one change to see if it works now? Syndra sends one waiting change and nothing else.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Not now" }));
    expect(tryAgain()[0]).toBe(button);
    expect(document.activeElement).toBe(button);
    expect(button.getAttribute("aria-expanded")).toBe("false");
  });

  it("asks one account's question by name", () => {
    state.health = withRecords([narrowRec]);
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    expect(screen.getByText("Send Bianca Belair's change to see if it takes now? Syndra sends that one change and nothing else.")).toBeTruthy();
  });

  it("sends the pressed record, its time as read, and the yes", async () => {
    state.health = withRecords([ownRec]);
    state.answer = { ending: "unproved", narrowed: false, subject: RHEA };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Send one change" })));
    expect(state.sent).toEqual([{ fn: "user.update", subject: RHEA, seenAt: ownRec.seen_at }]);
  });

  it("puts Works again in the seat with no box when no record stands, and moves focus to it", async () => {
    state.health = withRecords([ownRec]);
    state.after = withRecords(undefined);
    state.answer = { ending: "took", narrowed: false, subject: RHEA };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Send one change" })));
    const outcome = await screen.findByText("TrueNAS made the change this time. Syndra uses that function again and is sending what waited.");
    expect(screen.getByText("Works again")).toBeTruthy();
    expect(tryAgain()).toHaveLength(0);
    await waitFor(() => expect(outcome.closest("[tabindex='-1']")).toBe(document.activeElement));
    const answer = outcome.closest('[role="status"]') as HTMLElement;
    expect(answer.closest("[data-answer]")).not.toBeNull();
    expect(answer.className).not.toMatch(/\bborder\b|rounded|bg-surface/);
  });

  it("says a took above the records still standing", async () => {
    state.after = withRecords([narrowRec]);
    state.answer = { ending: "took", narrowed: false, subject: RHEA };
    renderTarget();
    fireEvent.click(within(screen.getByText("Rhea Ripley").closest("[data-stopped-record]") as HTMLElement).getByRole("button", { name: "Try again" }));
    await send();
    await waitFor(() => expect(document.querySelector("[data-stopped-gone]")?.textContent).toBe("Works again. TrueNAS made the change this time. Syndra uses that function again and is sending what waited. Nothing for you to do."));
  });

  it("answers beside the record it was pressed on, even once that record is rewritten for another account", async () => {
    state.health = withRecords([ownRec]);
    state.after = withRecords([{ ...ownRec, subject: BIANCA, seen_at: "2026-12-28T09:00:00Z" }]);
    state.answer = { ending: "same", narrowed: false, subject: BIANCA };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Send one change" })));
    await waitFor(() =>
      expect(said("Bianca Belair").textContent).toBe("Still the same. TrueNAS accepted Bianca Belair's change twice and didn't make it. Nothing else was sent. Check TrueNAS, or update the add-on."),
    );
    expect(document.activeElement).toBe(tryAgain()[0]);
  });

  it("says another send was running when the lock was held", async () => {
    state.health = withRecords([ownRec]);
    state.answer = { ending: "unsent", narrowed: false, subject: RHEA, why: { reason: "drain_in_progress" } };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Send one change" })));
    await waitFor(() => expect(said("Rhea Ripley").textContent).toBe("Nothing was sent. Another send was running, so nothing was tested. Press Try again in a moment."));
  });

  it("words RETRY_REFUSED by the code and the read after it, never by the backend's prose, and never sends the reader to Read again", async () => {
    const refused = () => new ApiError(409, { error: "RETRY_REFUSED", message: "Press anything at all." }, "POST");
    // The pressed record still stands, rewritten: said above the records, which show it as it is now.
    state.health = withRecords([ownRec, narrowRec]);
    state.after = withRecords([{ ...ownRec, seen_at: "2026-12-28T09:00:00Z" }, narrowRec]);
    state.answer = refused();
    const { unmount } = renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(document.querySelector("[data-stopped-gone]")?.textContent).toBe("Nothing was sent. Something changed on Ringside NAS after this page loaded; it's shown below as it is now."));
    expect(said("Rhea Ripley").textContent).toBe("");
    unmount();
    // The pressed record gone, others stand: changed since the page was read.
    state.health = withRecords([ownRec, narrowRec]);
    state.after = withRecords([narrowRec]);
    const second = renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(document.querySelector("[data-stopped-gone]")?.textContent).toBe("Nothing was sent. Something changed on Ringside NAS after this page loaded; it's shown below as it is now."));
    second.unmount();
    // The pressed record as it was: the add-on refused, it has nothing stopped there. For an account...
    state.health = withRecords([ownRec, narrowRec]);
    state.after = undefined;
    const third = renderTarget();
    fireEvent.click(tryAgain()[1]);
    await send();
    await waitFor(() => expect(document.querySelector("[data-stopped-gone]")?.textContent).toBe("Nothing was sent. The add-on has nothing stopped for this account. Nothing for you to do."));
    third.unmount();
    // ...and for the function's own record.
    const fourth = renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(document.querySelector("[data-stopped-gone]")?.textContent).toBe("Nothing was sent. The add-on has nothing stopped for this function. Nothing for you to do."));
    fourth.unmount();
    // The read after it failed: the page's read is from before the press, so nothing is claimed of it.
    state.health = withRecords([ownRec, narrowRec]);
    state.after = withRecords([narrowRec]);
    state.refetchFails = true;
    const fifth = renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() =>
      expect(document.querySelector("[data-stopped-gone]")?.textContent).toBe(
        "Nothing was sent. Something changed on Ringside NAS after this page loaded, and it isn't answering right now. This page updates when it does.",
      ),
    );
    fifth.unmount();
    state.refetchFails = false;
    // Nothing stands at all: the seat, neutral, never grave.
    state.health = withRecords([ownRec]);
    state.after = withRecords(undefined);
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    const answer = await waitFor(() => document.querySelector("[data-answer]") as HTMLElement);
    expect(answer.textContent).toBe("Nothing is stopped nowNothing for you to do.");
    expect(answer.querySelector('[role="alert"]')).toBeNull();
    expect(document.body.textContent).not.toMatch(/Read again|Press anything/);
  });

  it("says any other failure as every write does, by its code: the add-on's raw error never, a fault not confirmed with its reference", async () => {
    state.health = withRecords([ownRec]);
    state.answer = new ApiError(409, { error: "OPERATION_UNAVAILABLE", message: 'addon truenas: operation "function.retry" is unavailable: gone' }, "POST");
    const { unmount } = renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(said("Rhea Ripley").textContent).toBe("Nothing was sent. That system cannot do this right now. Try again in a minute. If it keeps failing, ask makerspace staff."));
    unmount();
    // Syndra's own fault before the send: nothing went out, with its reference to quote.
    state.answer = new ApiError(500, { error: "RETRY_FAILED", message: "Syndra's server had a problem.", details: { request_id: "req-cena-01" } }, "POST");
    const second = renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(said("Rhea Ripley").textContent).toMatch(/^Nothing was sent\. Syndra's server had a problem\. Try again in a minute\..+req-cena-01/));
    second.unmount();
    // A fault after the send may have sent the one change: not confirmed, with where to check.
    state.answer = new ApiError(500, { error: "INTERNAL_ERROR", message: "Syndra's server had a problem." }, "POST");
    const third = renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(said("Rhea Ripley").textContent).toMatch(/^Not confirmed\. Syndra's server had a problem\. Some of this may have gone through\./));
    third.unmount();
    // A cooldown counts down in its own step.
    state.answer = new ApiError(429, { error: "FRESH_READ_COOLDOWN", message: "the server's words", retry_after: 30 }, "POST");
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(said("Rhea Ripley").textContent).toMatch(/^Nothing was sent\. .* You can try again in \d+ s\.$/));
    // ...and ticks: once the wait is over, its step says so.
    const later = vi.spyOn(Date, "now").mockReturnValue(Date.now() + 31_000);
    await waitFor(() => expect(said("Rhea Ripley").textContent).toMatch(/Press the same button once more\.$/), { timeout: 2500 });
    later.mockRestore();
  });

  it("says a change settled before it went out, with nothing for the reader to do", async () => {
    state.health = withRecords([ownRec]);
    state.answer = { ending: "unsent", narrowed: false, subject: RHEA, why: { reason: "row_settled" } };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(said("Rhea Ripley").textContent).toBe("Nothing was sent. That change was settled before it went out. Nothing for you to do."));
  });

  it("hides a seat answer once a later poll brings a record back, as 9h's does, and never moves it beside that record", async () => {
    state.health = withRecords([ownRec]);
    state.after = withRecords(undefined);
    state.answer = { ending: "took", narrowed: false, subject: RHEA };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    const answer = await waitFor(() => document.querySelector("[data-answer]") as HTMLElement);
    await waitFor(() => expect(document.activeElement).toBe(answer));
    (document.activeElement as HTMLElement).blur();
    poll(withRecords([narrowRec]));
    expect(document.querySelector("[data-answer]")).toBeNull();
    expect(document.querySelector("[data-stopped-gone]")?.textContent).toBe("");
    expect(said("Bianca Belair").textContent).toBe("");
  });

  it("puts an answer beside or above as it lands, never in the seat; a later poll that empties the records says nothing is stopped there, with focus", async () => {
    state.health = withRecords([ownRec, narrowRec]);
    state.answer = { ending: "same", narrowed: false, subject: RHEA };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(said("Rhea Ripley").textContent).toMatch(/^Still the same\./));
    poll(withRecords(undefined));
    const answer = await waitFor(() => document.querySelector("[data-answer]") as HTMLElement);
    expect(answer.textContent).toBe("Nothing is stopped nowNothing for you to do.");
    expect(answer.textContent).not.toMatch(/Still the same/);
    await waitFor(() => expect(document.activeElement).toBe(answer));
  });

  it("keeps an answer with the record it was pressed on: a later read that replaces that record drops it", async () => {
    state.health = withRecords([ownRec]);
    state.answer = { ending: "same", narrowed: false, subject: RHEA };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(said("Rhea Ripley").textContent).toMatch(/^Still the same\./));
    poll(withRecords([{ ...ownRec, seen_at: "2026-12-28T10:00:00Z" }]));
    expect(said("Rhea Ripley").textContent).toBe("");
    expect(document.querySelector("[data-stopped-gone]")?.textContent).toBe("");
  });

  it("sends once however often Send is pressed, keeps focus on it while it runs, and leaves the other records' Try again on", async () => {
    state.health = withRecords([ownRec, narrowRec]);
    state.answer = { ending: "same", narrowed: false, subject: RHEA };
    let release!: () => void;
    state.hold = new Promise((r) => (release = r));
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    const sendButton = screen.getByRole("button", { name: "Send one change" });
    sendButton.focus();
    fireEvent.click(sendButton);
    fireEvent.click(sendButton);
    expect(state.sent).toHaveLength(1);
    expect(document.activeElement).toBe(sendButton);
    expect(sendButton.getAttribute("aria-disabled")).toBe("true");
    expect(sendButton.hasAttribute("disabled")).toBe(false);
    const [own, other] = tryAgain();
    expect(own.getAttribute("aria-disabled")).toBe("true");
    expect(other.getAttribute("aria-disabled")).toBeNull();
    // The other record's Send says why it is off.
    fireEvent.click(other);
    expect(screen.getAllByText("Syndra sends one change at a time. This one can go when the other answers.")).toHaveLength(1);
    await act(async () => release());
    await waitFor(() => expect(document.activeElement).toBe(tryAgain()[0]));
  });

  it("leaves focus where the send's answer puts it when the read it waits on removes the asked record", async () => {
    state.health = withRecords([ownRec, narrowRec]);
    state.after = withRecords([ownRec]);
    state.answer = { ending: "took", narrowed: true, subject: BIANCA };
    renderTarget();
    fireEvent.click(tryAgain()[1]);
    const sendButton = screen.getByRole("button", { name: "Send one change" });
    sendButton.focus();
    const focus = vi.spyOn(HTMLElement.prototype, "focus");
    await send();
    await waitFor(() => expect(document.querySelector("[data-stopped-gone]")?.textContent).toMatch(/^Works again\./));
    // One move only: to the Try again left, by the answer, never first by the lost-record fallback.
    expect(focus.mock.calls.length).toBe(1);
    focus.mockRestore();
  });

  it("keeps the records and their answers out of the notice's live region, each answer line polite on its own", () => {
    renderTarget();
    const status = screen.getByText("TrueNAS accepted a change twice and didn't make it.").closest('[role="status"]')!;
    expect(status.querySelector("[data-stopped-record]")).toBeNull();
    expect(status.closest("[data-notice]")!.querySelector("[data-stopped-record]")).not.toBeNull();
    for (const el of document.querySelectorAll("[data-stopped-said], [data-stopped-gone]")) expect(el.getAttribute("aria-live")).toBe("polite");
  });

  it("names its question only while open, describes each Try again by its account, and brings the question into view", async () => {
    const into = vi.fn();
    Element.prototype.scrollIntoView = into;
    renderTarget();
    const [own] = tryAgain();
    expect(own.hasAttribute("aria-controls")).toBe(false);
    expect(document.getElementById(own.getAttribute("aria-describedby")!.split(" ")[0])?.textContent).toBe("Rhea Ripley");
    fireEvent.click(own);
    const fold = document.getElementById(own.getAttribute("aria-controls")!);
    expect(fold?.textContent).toMatch(/^Send one change to see if it works now\?/);
    await waitFor(() => expect(into).toHaveBeenCalledWith(expect.objectContaining({ block: "nearest" })));
  });

  it("gives focus to the first Try again left when a read removes the record whose question has it", async () => {
    state.health = withRecords([ownRec, narrowRec]);
    renderTarget();
    fireEvent.click(tryAgain()[1]);
    screen.getByRole("button", { name: "Send one change" }).focus();
    poll(withRecords([{ ...narrowRec, subject: RHEA }]));
    await waitFor(() => expect(document.activeElement).toBe(tryAgain()[0]));
    expect(screen.queryByRole("button", { name: "Send one change" })).toBeNull();
  });

  it("never takes focus from where the reader moved it when a later poll empties the records (WCAG 2.4.3, 3.2.5)", async () => {
    state.health = withRecords([ownRec, narrowRec]);
    state.answer = { ending: "same", narrowed: false, subject: RHEA };
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await send();
    await waitFor(() => expect(said("Rhea Ripley").textContent).toMatch(/^Still the same\./));
    const elsewhere = document.body.appendChild(document.createElement("button"));
    elsewhere.focus();
    poll(withRecords(undefined));
    await waitFor(() => expect(document.querySelector("[data-answer]")).not.toBeNull());
    expect(document.activeElement).toBe(elsewhere);
    elsewhere.remove();
  });

  it("gives focus to the first Try again that can be pressed when a read removes the asked record", async () => {
    // The function's own record, changed (its Try again off), then two accounts of another function.
    const second = { ...narrowRec, subject: "289471021834760199" };
    const health = withRecords([ownRec], {}, "changed");
    health.version_check!.functions!.push({ name: "zfs.snapshot", effect: "write", verdict: "unchanged", observed: [narrowRec, second] });
    state.health = health;
    renderTarget();
    const [off, asked] = tryAgain();
    expect(off.getAttribute("aria-disabled")).toBe("true");
    fireEvent.click(asked);
    screen.getByRole("button", { name: "Send one change" }).focus();
    const rest = withRecords([ownRec], {}, "changed");
    rest.version_check!.functions!.push({ name: "zfs.snapshot", effect: "write", verdict: "unchanged", observed: [second] });
    poll(rest);
    await waitFor(() => expect(document.activeElement).toBe(tryAgain()[1]));
  });

  it("closes an open question once a poll says its function changed, focus back on its Try again", async () => {
    state.health = withRecords([ownRec]);
    renderTarget();
    const button = tryAgain()[0];
    fireEvent.click(button);
    screen.getByRole("button", { name: "Send one change" }).focus();
    poll(withRecords([ownRec], {}, "changed"));
    expect(button.getAttribute("aria-expanded")).toBe("false");
    expect(button.getAttribute("aria-disabled")).toBe("true");
    await waitFor(() => expect(document.activeElement).toBe(button));
  });

  it("returns focus to the closed question's own Try again, not the first that can be pressed", async () => {
    const withSnapshot = (verdict: VersionFunction["verdict"]) => {
      const h = withRecords([ownRec]);
      h.version_check!.functions!.push({ name: "zfs.snapshot", effect: "write", verdict, observed: [narrowRec] });
      return h;
    };
    state.health = withSnapshot("unchanged");
    renderTarget();
    const asked = tryAgain()[1];
    fireEvent.click(asked);
    screen.getByRole("button", { name: "Send one change" }).focus();
    poll(withSnapshot("changed"));
    expect(asked.getAttribute("aria-disabled")).toBe("true");
    await waitFor(() => expect(document.activeElement).toBe(asked));
  });

  it("leads one account's stop with the people too, in danger", () => {
    state.health = withRecords([narrowRec], { waiting_removals: 1 });
    renderTarget();
    const title = screen.getByText("1 person whose access was revoked still has it on Ringside NAS.");
    expect(title.closest("[data-notice]")?.className).toMatch(/danger/);
  });
});

describe("the functions row and its list (Advanced)", () => {
  it("seats a stopped function as stopped, and says each record under it", async () => {
    renderTarget("advanced");
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("1 of 2 stopped")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show the list" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Stopped")).toBeTruthy();
    const own = within(dialog).getByText("Rhea Ripley", { selector: "strong" }).parentElement!;
    expect(own.textContent).toMatch(/^Rhea Ripley's account, \d\d:\d\d on \d+ [A-Z][a-z]+$/);
    expect(within(dialog).getByText(/^Not for Bianca Belair, since \d\d:\d\d on \d+ [A-Z][a-z]+$/)).toBeTruthy();
    expect(within(dialog).getByText(/^Stopped because of it: /)).toBeTruthy();
    expect(within(dialog).queryByRole("button", { name: "Try again" })).toBeNull();
  });

  it("seats an account-only stop as Not for n accounts, the function checked fine", async () => {
    state.health = withRecords([narrowRec]);
    renderTarget("advanced");
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("Not for 1 account")).toBeTruthy();
    // Checked fine: not named among the functions off.
    expect(within(row).queryByText("user.update")).toBeNull();
  });

  it("seats a stopped and a changed function together as off", () => {
    state.health = withRecords([ownRec]);
    state.health.version_check!.functions!.push({ name: "audit.query", effect: "read", verdict: "missing" });
    renderTarget("advanced");
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("2 of 3 off")).toBeTruthy();
  });

  it("counts a function both stopped and changed once, as off, names it once, and says both under it", async () => {
    state.health = withRecords([ownRec], {}, "changed");
    renderTarget("advanced");
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("1 of 2 off")).toBeTruthy();
    expect(within(row).getByText("user.update")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show the list" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Stopped, changed")).toBeTruthy();
    expect(within(dialog).getByText(CHANGED_DETAIL)).toBeTruthy();
    expect(within(dialog).getByText(ownRec.detail)).toBeTruthy();
  });

  it("seats a changed function beside an account-only stop as 9h's count, not the accounts", () => {
    state.health = withRecords([narrowRec]);
    state.health.version_check!.state = "changed";
    state.health.version_check!.functions!.push({ name: "audit.query", effect: "read", verdict: "missing" });
    renderTarget("advanced");
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("1 of 3 changed")).toBeTruthy();
  });
});
