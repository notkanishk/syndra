// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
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
  /** The page's reads, told when the health changes, as a refetch tells them. */
  listeners: new Set<() => void>(),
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
    // As the real hook: the answer, then the health read it awaits, then the press resolves.
    useRetryFunction: () => {
      const [isPending, setPending] = useState(false);
      return {
        isPending,
        mutateAsync: async (input: unknown) => {
          state.sent.push(input);
          setPending(true);
          await Promise.resolve();
          if (state.after) {
            state.health = state.after;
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
const fixture = held as unknown as TargetHealthWire;
const update = fixture.version_check!.functions![0];
const [ownRec, narrowRec] = update.observed!;
/** The fixture with `user.update`'s records replaced, its verdict following the schema's rule. */
function withRecords(observed: Observed[] | undefined, more: Partial<TargetHealthWire> = {}): TargetHealthWire {
  const own = observed?.some((r) => !r.narrowed);
  const fn = { ...update, observed, verdict: own ? ("changed" as const) : ("unchanged" as const), ...(own ? {} : { detail: undefined, holds: undefined }) };
  if (!observed) delete fn.observed;
  return {
    ...fixture,
    version_check: { ...fixture.version_check!, state: own ? "changed" : "unchanged", functions: [fn, ...fixture.version_check!.functions!.slice(1)] },
    ...more,
  };
}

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
});

describe("a stopped function's notice", () => {
  it("says the function's own record with its step, and lists each record A to Z with its own Try again", () => {
    renderTarget();
    expect(screen.getByText("TrueNAS accepted a change twice and didn't make it.")).toBeTruthy();
    expect(screen.getByText("Syndra has stopped using that function, so it can't repeat this. Changes that need it wait unsent.")).toBeTruthy();
    expect(screen.getByText("Check Rhea Ripley's account in TrueNAS, then press its Try again.")).toBeTruthy();
    const records = [...document.querySelectorAll("[data-stopped-record]")];
    expect(records.map((r) => r.querySelector("[data-stopped-who]")?.textContent)).toEqual(["Bianca Belair", "Rhea Ripley"]);
    expect(within(records[0] as HTMLElement).getByText(narrowRec.detail)).toBeTruthy();
    expect(within(records[1] as HTMLElement).getByText(ownRec.detail)).toBeTruthy();
    expect(records.map((r) => within(r as HTMLElement).getAllByRole("button", { name: "Try again" }).length)).toEqual([1, 1]);
    expect(document.body.textContent).not.toContain(RHEA);
    // Not 9h's notice: a stopped function is not a changed one.
    expect(screen.queryByText(/changed (a function|\d+ functions|functions) Syndra uses/)).toBeNull();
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
    expect(title.closest('[role="status"]')?.className).toMatch(/danger/);
    expect(screen.getByText(/their revocations wait unsent\. They are listed under Unfinished revocations\.$/)).toBeTruthy();
    expect(screen.getAllByText(/whose access was revoked/)).toHaveLength(1);
  });

  it("gives a function whose shape changed no Try again, and keeps 9h's notice for it", () => {
    state.health = withRecords(undefined, {
      version_check: { ...fixture.version_check!, functions: [{ name: "user.update", effect: "write", verdict: "changed", detail: "smb: was boolean, now string" }] },
    });
    renderTarget();
    expect(tryAgain()).toHaveLength(0);
    expect(screen.getByText("TrueNAS 26.04.0 changed a function Syndra uses.")).toBeTruthy();
  });

  it("beside a changed function, 9h's notice counts only that one", () => {
    state.health = withRecords([ownRec]);
    state.health.version_check!.functions!.push({ name: "audit.query", effect: "read", verdict: "missing" });
    renderTarget();
    expect(screen.getByText("TrueNAS 26.04.0 changed a function Syndra uses.")).toBeTruthy();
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

  it("puts Works again in the seat when no record stands, and moves focus to it", async () => {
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
  });

  it("says a took above the records still standing", async () => {
    state.after = withRecords([narrowRec]);
    state.answer = { ending: "took", narrowed: false, subject: RHEA };
    renderTarget();
    fireEvent.click(within(screen.getByText("Rhea Ripley").closest("[data-stopped-record]") as HTMLElement).getByRole("button", { name: "Try again" }));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Send one change" })));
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

  it("says a refusal in the backend's own sentence", async () => {
    state.health = withRecords([ownRec]);
    const sentence = "Nothing was sent. What Syndra stopped has changed since this page was read, so there was nothing to try. Press Read again.";
    state.answer = new ApiError(409, { error: "RETRY_REFUSED", message: sentence }, "POST");
    renderTarget();
    fireEvent.click(tryAgain()[0]);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Send one change" })));
    await waitFor(() => expect(said("Rhea Ripley").textContent).toBe(sentence));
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
    expect(within(dialog).getByText(/^Rhea Ripley's account, /)).toBeTruthy();
    expect(within(dialog).getByText(/^Not for Bianca Belair, since /)).toBeTruthy();
    expect(within(dialog).getByText(/^Stopped because of it: /)).toBeTruthy();
    expect(within(dialog).queryByRole("button", { name: "Try again" })).toBeNull();
  });

  it("seats an account-only stop as Not for n accounts, the function checked fine", async () => {
    state.health = withRecords([narrowRec]);
    renderTarget("advanced");
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("Not for 1 account")).toBeTruthy();
  });

  it("seats a stopped and a changed function together as off", () => {
    state.health = withRecords([ownRec]);
    state.health.version_check!.functions!.push({ name: "audit.query", effect: "read", verdict: "missing" });
    renderTarget("advanced");
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("2 of 3 off")).toBeTruthy();
  });
});
