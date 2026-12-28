// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState, type ReactElement } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { TargetOverview } from "@/components/targets/TargetOverview";
import { UiViewProvider } from "@/lib/ui-view";
import type { TargetHealthWire, TargetSummary, VersionFunction } from "@/lib/queries/useTargets";
import { asRead, readNow } from "@/test-utils/wire";

/**
 * Slice 9h, option B: the version check on the system page. A notice that says who still has access and
 * what to do; in Advanced, the health report's row "Functions Syndra uses" and its dialog. Calm at rest.
 */

const miss = { value: undefined, resolved: true } as const;
vi.mock("@/lib/queries/useNameResolver", () => ({
  useNameResolver: () => ({ resolveUser: () => miss, resolveProject: () => miss, resolveRole: () => miss, resolveBundle: () => miss }),
}));

const state = {
  health: {} as TargetHealthWire,
  /** What the next Read again answers with. */
  next: undefined as TargetHealthWire | undefined,
  /** The press answers before the page's own copy has it (the query cache notifies after the press ends). */
  late: false,
};

vi.mock("@/lib/queries/useTargetSystemHealth", () => ({
  useTargetSystemHealth: () => ({ data: asRead({ alerts: [], pools: [], services: [] }), isLoading: false, isError: false, dataUpdatedAt: Date.now() }),
}));

const roster: TargetSummary[] = [
  {
    target: "truenas",
    name: "Ringside NAS",
    name_from: "operator",
    registered: true,
    auth_mode: "derived",
    callable: true,
    operations: [],
    circuit_open: false,
    project: { id: "p1", name: "Network storage" },
  } as unknown as TargetSummary,
];

vi.mock("@/lib/queries/useTargets", async () => {
  const actual = await vi.importActual<typeof import("@/lib/queries/useTargets")>("@/lib/queries/useTargets");
  const inert = () => ({ mutate: vi.fn(), mutateAsync: vi.fn(), isPending: false, error: null, data: undefined, reset: vi.fn() });
  return {
    ...actual,
    useTargets: () => ({ data: roster, isLoading: false, error: null }),
    useTargetHealth: () => ({ data: actual.healthReplyOf({ read: readNow(), ...state.health }), isLoading: false, error: null }),
    // A real press: Reading while it asks, then the page has the fresh read.
    useTargetHealthAgain: () => {
      const [pending, setPending] = useState(false);
      return {
        pending,
        error: null,
        errorAt: undefined,
        press: async () => {
          setPending(true);
          await Promise.resolve();
          const reply = state.next ?? state.health;
          if (!state.late) state.health = reply;
          setPending(false);
          return actual.healthReplyOf({ read: readNow(), ...reply });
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
const auto = vi.hoisted(() => ({ on: null as boolean | null }));
vi.mock("@/lib/queries/useIndicators", async (orig) => ({ ...(await orig<typeof import("@/lib/queries/useIndicators")>()), useAutoRetry: () => auto.on }));
vi.mock("@/components/targets/MergeFindings", () => ({ MergeFindings: () => null }));
vi.mock("@/components/targets/DormantAccounts", () => ({ DormantAccounts: () => null }));
vi.mock("@/components/targets/PeopleOnTarget", () => ({ PeopleOnTarget: () => null }));

const fn = (name: string, effect: "read" | "write", verdict: VersionFunction["verdict"] = "unchanged", more: Partial<VersionFunction> = {}): VersionFunction => ({
  name,
  effect,
  verdict,
  ...more,
});
const FUNCTIONS = [
  fn("user.update", "write", "changed", { detail: "smb: was boolean, now string", holds: ["password.set", "mystery.op"] }),
  fn("Pool.query", "read"),
  fn("audit.query", "read", "missing"),
  fn("group.create", "write"),
];
const answering = { reachable: true, lifecycle: "active", status: "answering", product: "TrueNAS", product_version: "TrueNAS-26.04.0" } as const;
const held = (more: Partial<TargetHealthWire> = {}): TargetHealthWire => ({
  ...answering,
  version_check: { state: "changed", version: "TrueNAS-26.04.0", functions: FUNCTIONS },
  ...more,
});
const atRest = (more: Partial<TargetHealthWire> = {}): TargetHealthWire => ({
  ...answering,
  version_check: { state: "unchanged", version: "TrueNAS-99.1", functions: FUNCTIONS.map((f) => ({ ...f, verdict: "unchanged" as const, detail: undefined, holds: undefined })) },
  ...more,
});

function renderTarget(view: "basic" | "advanced" = "advanced") {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <UiViewProvider isOperator initialView={view}>
        <TargetOverview target="truenas" />
      </UiViewProvider>
    </QueryClientProvider>,
  );
}

const notice = () => screen.queryByText(/changed (a function|\d+ functions|functions) Syndra uses\.|whose access was revoked/);
const showTheList = () => screen.queryByRole("button", { name: "Show the list" });

beforeEach(() => {
  state.health = atRest();
  state.next = undefined;
  state.late = false;
});

/** The page again, as a poll that lands redraws it: same tree, so nothing remounts. */
function redraw(rerender: (ui: ReactElement) => void, view: "basic" | "advanced" = "advanced") {
  rerender(
    <QueryClientProvider client={new QueryClient()}>
      <UiViewProvider isOperator initialView={view}>
        <TargetOverview target="truenas" />
      </UiViewProvider>
    </QueryClientProvider>,
  );
}
const notAnswered = { read: { state: "none", reason: "addon_unreachable", cause: "no_answer" }, status: "answering" } as TargetHealthWire;

describe("at rest", () => {
  it("draws no notice and no version row on any version, and the row keeps its seat in Advanced", () => {
    renderTarget();
    expect(notice()).toBeNull();
    expect(screen.queryByText(/Untested|version/i, { selector: "[data-card-row] *" })).toBeNull();
    expect(screen.getByText("Accepting changes. Nothing is in flight.")).toBeTruthy();
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("4")).toBeTruthy();
    expect(row.tagName).not.toBe("BUTTON");
    expect(showTheList()?.getAttribute("aria-haspopup")).toBe("dialog");
    expect(showTheList()?.hasAttribute("aria-expanded")).toBe(false);
  });
});

describe("while held", () => {
  it("draws one warn notice, and no 'Accepting changes'", () => {
    state.health = held();
    renderTarget();
    expect(screen.getByText("TrueNAS 26.04.0 changed 2 functions Syndra uses.")).toBeTruthy();
    expect(screen.getByText(/Changes that need them wait unsent\. Everything else works\./)).toBeTruthy();
    expect(screen.queryByText(/Accepting changes/)).toBeNull();
  });

  // Fails safe: a held check whose functions all read unchanged still draws the notice.
  it("still draws while the check is held though no listed function is changed", () => {
    state.health = held({ version_check: { state: "changed", version: "TrueNAS-26.04.0", functions: [fn("Pool.query", "read")] } });
    renderTarget();
    expect(notice()).not.toBeNull();
  });

  it("leads with the people when revocations wait, and is danger", () => {
    state.health = held({ waiting_removals: 3 });
    renderTarget();
    const title = screen.getByText("3 people whose access was revoked still have it on Ringside NAS.");
    expect(title.closest("[data-notice]")?.className).toMatch(/danger/);
  });

  it("still draws when the add-on did not answer and revocations wait", () => {
    state.health = { read: { state: "none", reason: "addon_unreachable", cause: "no_answer" }, status: "answering", waiting_removals: 3 } as TargetHealthWire;
    renderTarget();
    expect(screen.getByText("3 people whose access was revoked still have it on Ringside NAS.")).toBeTruthy();
    expect(screen.getByText(/Their revocations wait unsent until Ringside NAS's add-on is updated\./)).toBeTruthy();
  });

  it("names the changed functions under the row in Advanced, and none anywhere in Basic", () => {
    state.health = held();
    const { unmount } = renderTarget();
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(within(row).getByText("user.update, audit.query".split(", ").sort().join(", "))).toBeTruthy();
    expect(within(row).getByText("2 of 4 changed")).toBeTruthy();
    unmount();
    renderTarget("basic");
    expect(showTheList()).toBeNull();
    expect(document.body.textContent).not.toMatch(/user\.update|audit\.query|group\.create/);
  });
});

describe("the dialog", () => {
  it("holds every function once, A to Z without regard to case, the changed ones in place; Close is its only control", async () => {
    state.health = held({ waiting_removals: 3, waiting_by_function: { "user.update": 5, "audit.query": 1, "group.create": 4, "not.in.report": 9 } });
    renderTarget();
    fireEvent.click(showTheList()!);
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Functions Syndra uses")).toBeTruthy();
    const names = within(dialog).getAllByRole("listitem").map((li) => li.querySelector("[data-mono], .type-mono, code")?.textContent ?? li.textContent);
    expect(names.map((n) => n!.split(/Read|Write/)[0])).toEqual(["audit.query", "group.create", "Pool.query", "user.update"]);
    // The people line first, word for word the notice's title.
    expect(within(dialog).getByText(/^3 people whose access was revoked still have it on Ringside NAS\. TrueNAS 26\.04\.0 changed 2 functions Syndra uses\. Update the add-on\.$/)).toBeTruthy();
    expect(within(dialog).getByText("smb: was boolean, now string")).toBeTruthy();
    expect(within(dialog).getByText("TrueNAS no longer lists it for Syndra's key.")).toBeTruthy();
    // A held operation in What it can do's words; one with no label never as its id.
    expect(within(dialog).getByText(/^Held because of it: Lets a member set their own storage password, never logged; Something Ringside NAS can do that Syndra has no name for\.$/)).toBeTruthy();
    expect(dialog.textContent).not.toContain("mystery.op");
    // Each its own count; none for an unchanged function, none drawn for a name the report does not list.
    expect(within(dialog).getByText("5 changes wait on it.")).toBeTruthy();
    expect(within(dialog).getByText("1 change waits on it.")).toBeTruthy();
    expect(dialog.textContent?.match(/not\.in\.report|[49] changes|[^.\d]0 changes? wait/)?.[0]).toBeUndefined();
    const controls = within(dialog).getAllByRole("button").filter((b) => b.tabIndex !== -1);
    expect(controls.map((b) => b.textContent)).toEqual(["Close"]);
  });

  it("says no count when nothing sends one, and never 0", async () => {
    state.health = held();
    renderTarget();
    fireEvent.click(showTheList()!);
    const dialog = await screen.findByRole("dialog");
    expect(dialog.textContent).not.toMatch(/wait(s)? on it/);
  });

  it("says when the functions were checked, once, and the read alone when the add-on gives no time", async () => {
    state.health = held({ version_check: { state: "changed", version: "TrueNAS-26.04.0", functions: FUNCTIONS, checked_at: new Date().toISOString() } });
    const { unmount } = renderTarget();
    fireEvent.click(showTheList()!);
    let dialog = await screen.findByRole("dialog");
    expect(dialog.textContent?.match(/Checked \d\d:\d\d/g)).toHaveLength(1);
    // The board's way, today too (9j fix round 1): "Checked 14:05 on 9 Nov."
    expect(dialog.textContent).toMatch(/Checked \d\d:\d\d on \d+ [A-Z][a-z]+\. Ringside NAS was read just now\./);
    expect(within(dialog).getAllByRole("listitem").some((li) => /\d\d:\d\d/.test(li.textContent ?? ""))).toBe(false);
    unmount();
    state.health = held();
    renderTarget();
    fireEvent.click(showTheList()!);
    dialog = await screen.findByRole("dialog");
    expect(dialog.textContent).not.toMatch(/Checked \d/);
    expect(dialog.textContent).toMatch(/Ringside NAS was read just now\./);
  });

  it("at rest ends on Nothing for you to do; Esc closes it and focus is back on Show the list", async () => {
    renderTarget();
    const opener = showTheList()!;
    opener.focus();
    fireEvent.click(opener);
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/answers every function Syndra uses the way its add-on expects\. Nothing for you to do\.$/)).toBeTruthy();
    fireEvent.keyDown(document.activeElement ?? dialog, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(document.activeElement).toBe(showTheList()));
  });

  it("redraws in place when a read lands while it is open", async () => {
    state.health = held();
    const { rerender } = renderTarget();
    fireEvent.click(showTheList()!);
    await screen.findByRole("dialog");
    state.health = atRest();
    const client = new QueryClient();
    rerender(
      <QueryClientProvider client={client}>
        <UiViewProvider isOperator initialView="advanced">
          <TargetOverview target="truenas" />
        </UiViewProvider>
      </QueryClientProvider>,
    );
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).queryByText("Changed")).toBeNull();
    expect(within(dialog).getAllByText("Checked fine")).toHaveLength(4);
  });
});

describe("still checking", () => {
  it("is a neutral row in the reach card, never a notice, and the functions row has no button", () => {
    state.health = { ...answering, version_check: { state: "unread", functions: [] } };
    renderTarget();
    expect(notice()).toBeNull();
    expect(screen.getByText("Still checking TrueNAS")).toBeTruthy();
    expect(screen.queryByText(/Accepting changes/)).toBeNull();
    expect(screen.getByText("Not checked yet")).toBeTruthy();
    expect(showTheList()).toBeNull();
  });
});

describe("Read again", () => {
  it("says the hold still stands when it does", async () => {
    state.health = held();
    state.next = held();
    renderTarget();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Read again" })));
    await waitFor(() => expect(screen.getByText("Read just now: TrueNAS still answers them differently. Update the add-on, then read again.")).toBeTruthy());
  });

  it("puts the outcome in the notice's seat when it finds nothing held, and moves focus to it", async () => {
    state.health = held();
    state.next = atRest({ version_check: { state: "unchanged", version: "TrueNAS-26.04.0", functions: [] } });
    renderTarget();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Read again" })));
    const outcome = await screen.findByText("TrueNAS 26.04.0 answers every function Syndra uses the way its add-on expects.");
    expect(screen.getByText("Checked fine")).toBeTruthy();
    expect(screen.getByText(/^(Syndra sends what waited on its own, except any change that waits for you in Pending changes|What waited is in Pending changes)/)).toBeTruthy();
    await waitFor(() => expect(outcome.closest("[tabindex='-1']")).toBe(document.activeElement));
  });

  it("promises nothing of what waited while a stopped record stands (9j): its step only points at Pending changes", async () => {
    state.health = held();
    const rest = atRest();
    const own = { subject: "289471021834760197", detail: "user.update: asked locked: true, read locked: false", narrowed: false, seen_at: "2026-12-27T08:35:12Z" };
    state.next = { ...rest, version_check: { ...rest.version_check!, version: "TrueNAS-26.04.0", functions: rest.version_check!.functions!.map((f) => (f.name === "user.update" ? { ...f, observed: [own] } : f)) } };
    // The drain on: without the record this would promise Syndra sends what waited.
    auto.on = true;
    renderTarget();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Read again" })));
    await screen.findByText("TrueNAS 26.04.0 answers every function Syndra uses the way its add-on expects.");
    auto.on = null;
    expect(screen.getByText("What waited is in Pending changes. Open it to see what still waits.")).toBeTruthy();
    expect(screen.queryByText(/Syndra sends what waited on its own|press Send to send it/)).toBeNull();
  });

  // Owner, 28 Dec 2026: a read that leaves only a function both changed and stopped closes 9h's notice with no
  // answer of its own; 9j's notice says what to do, and focus goes to its Try again.
  it("says nothing when it leaves only a function both changed and stopped, and hands focus to Try again", async () => {
    state.health = held();
    const own = { subject: "289471021834760197", detail: "user.update: asked locked: true, read locked: false", narrowed: false, seen_at: "2026-12-27T08:35:12Z" };
    const v = held().version_check!;
    state.next = held({ version_check: { ...v, functions: v.functions!.map((f) => (f.name === "user.update" ? { ...f, observed: [own] } : { ...f, verdict: "unchanged" as const })) } });
    renderTarget();
    const button = screen.getByRole("button", { name: "Read again" });
    button.focus();
    await act(async () => fireEvent.click(button));
    await waitFor(() => expect(notice()).toBeNull());
    expect(screen.queryByText("Checked fine")).toBeNull();
    expect(screen.queryByText(/^Read just now/)).toBeNull();
    expect(document.querySelector("[data-answer]")).toBeNull();
    await waitFor(() => expect((document.activeElement as HTMLElement).dataset.try).toBeDefined());
  });

  // The same, with the page's own read late: 9j's Try again opens a render after the answer, and is watched for.
  const onlyStopped = () => {
    const own = { subject: "289471021834760197", detail: "user.update: asked locked: true, read locked: false", narrowed: false, seen_at: "2026-12-27T08:35:12Z" };
    const v = held().version_check!;
    return held({ version_check: { ...v, functions: v.functions!.map((f) => (f.name === "user.update" ? { ...f, observed: [own] } : { ...f, verdict: "unchanged" as const })) } });
  };
  const pressLate = async () => {
    state.health = held();
    state.next = onlyStopped();
    state.late = true;
    const view = renderTarget();
    const button = screen.getByRole("button", { name: "Read again" });
    button.focus();
    await act(async () => fireEvent.click(button));
    expect(document.querySelector("[data-try]")).toBeNull();
    return () => {
      state.health = state.next!;
      redraw(view.rerender);
    };
  };

  it("hands focus to Try again when it opens a render late", async () => {
    const land = await pressLate();
    land();
    await waitFor(() => expect((document.activeElement as HTMLElement).dataset.try).toBeDefined());
  });

  it("never takes focus the reader moved before Try again opened a render late (WCAG 2.4.3, 3.2.5)", async () => {
    const land = await pressLate();
    const elsewhere = document.body.appendChild(document.createElement("button"));
    elsewhere.focus();
    land();
    await screen.findAllByRole("button", { name: /Try again/ });
    expect(document.activeElement).toBe(elsewhere);
    elsewhere.remove();
  });

  it("stops watching for Try again after a second: a later click on blank <body> is the reader's own", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    let land: () => void;
    try {
      land = await pressLate();
      (document.activeElement as HTMLElement).blur();
      act(() => vi.advanceTimersByTime(1000));
    } finally {
      vi.useRealTimers();
    }
    land();
    await screen.findAllByRole("button", { name: /Try again/ });
    expect(document.activeElement).toBe(document.body);
  });

  it("never takes focus from where the reader moved it while the page's own read was late (WCAG 2.4.3, 3.2.5)", async () => {
    state.health = held();
    state.next = atRest();
    state.late = true;
    const { rerender } = renderTarget();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Read again" })));
    const elsewhere = screen.getByRole("button", { name: "Show the list" });
    elsewhere.focus();
    // The page's own read lands now: the answer shows, and focus stays where the reader put it.
    state.health = state.next;
    redraw(rerender);
    await screen.findByText("Checked fine");
    expect(document.activeElement).toBe(elsewhere);
  });

  it("never shows the outcome to a visit that found nothing held by itself", () => {
    renderTarget();
    expect(screen.queryByText("Checked fine", { selector: ".font-display" })).toBeNull();
  });
});

// Fix round 1 on PR 282 (Opus review, 28 Dec 2026).
describe("an add-on whose report lists no function", () => {
  const none = { ...answering, version_check: { state: "unchanged" as const, version: "TrueNAS-26.04.0", functions: [] } };
  it("draws the row with no count and no button, and keeps its seat", () => {
    state.health = none;
    renderTarget();
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(row.textContent).not.toMatch(/\d/);
    expect(showTheList()).toBeNull();
    expect(row.querySelector("[data-action-seat]")).not.toBeNull();
  });

  // Review finding 2 (PR 282): "Everything else works." is true only of named functions.
  it("says nothing of everything else working when no function is named", () => {
    state.health = { ...none, version_check: { ...none.version_check, state: "changed" } };
    renderTarget();
    expect(screen.getByText(/Changes that need them wait unsent\./)).toBeTruthy();
    expect(screen.queryByText(/Everything else works/)).toBeNull();
  });

  it("makes no claim over an empty list while held", () => {
    state.health = { ...none, version_check: { ...none.version_check, state: "changed" } };
    renderTarget();
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(row.textContent).not.toMatch(/0 of 0|\d/);
    expect(showTheList()).toBeNull();
  });
});

describe("the row's seat", () => {
  it("keeps its place while the add-on is still checking", () => {
    state.health = { ...answering, version_check: { state: "unread", functions: [] } };
    renderTarget();
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(row.querySelector("[data-action-seat]")).not.toBeNull();
  });
});

// One status column in every state, so the row breaks at the same width whatever the count says. jsdom
// lays nothing out, so the classes are the rule.
describe("the functions row's status column", () => {
  it.each([
    ["at rest", atRest(), "4"],
    ["held", held(), "2 of 4 changed"],
    ["unread", { ...answering, version_check: { state: "unread", functions: [] } } as TargetHealthWire, "Not checked yet"],
  ])("is STATUS_COL %s", (_, health, word) => {
    state.health = health;
    renderTarget();
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    const column = within(row).getByText(word).closest('[class~="tablet:w-(--seat-status)"]');
    expect(column).not.toBeNull();
    // Left in every state, like the held StatusSeat: the word never jumps sides between states.
    expect(column!.className).not.toContain("text-right");
  });

  it("is held, empty, where the report lists no function", () => {
    state.health = { ...answering, version_check: { state: "unchanged", version: "TrueNAS-26.04.0", functions: [] } };
    renderTarget();
    const row = screen.getByText("Functions Syndra uses").closest("[data-card-row]") as HTMLElement;
    expect(row.querySelector('[class~="tablet:w-(--seat-status)"]')?.textContent).toBe("");
  });
});

describe("what counts as changed", () => {
  it("is changed or missing only, never a function not read yet", () => {
    state.health = held({ version_check: { state: "changed", version: "TrueNAS-26.04.0", functions: [fn("user.update", "write", "changed"), fn("user.query", "read", "unread"), fn("group.create", "write")] } });
    renderTarget();
    expect(screen.getByText("1 of 3 changed")).toBeTruthy();
    expect(screen.getByText("TrueNAS 26.04.0 changed a function Syndra uses.")).toBeTruthy();
  });
});

describe("a read that does not answer while held", () => {
  it("keeps the notice as it was, people waiting or not", () => {
    state.health = held({ waiting_removals: 3 });
    const { rerender } = renderTarget();
    state.health = { ...notAnswered, waiting_removals: 3 };
    redraw(rerender);
    expect(screen.getByText("3 people whose access was revoked still have it on Ringside NAS.")).toBeTruthy();
    expect(screen.getByText(/TrueNAS 26\.04\.0 changed 2 functions Syndra uses, so their revocations wait unsent/)).toBeTruthy();
  });

  it("says Not read after a Read again that found nothing, and the notice stays", async () => {
    state.health = held();
    state.next = notAnswered;
    renderTarget();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Read again" })));
    await waitFor(() => expect(screen.getByText("Not read.")).toBeTruthy());
    expect(screen.getByText("TrueNAS 26.04.0 changed 2 functions Syndra uses.")).toBeTruthy();
  });
});

describe("Read again, judged on its own answer", () => {
  it("clears on the reply it got, even before the page's copy has it", async () => {
    state.health = held();
    state.next = atRest();
    state.late = true;
    const { rerender } = renderTarget();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Read again" })));
    expect(screen.queryByText(/Read just now: TrueNAS still answers them differently/)).toBeNull();
    state.health = atRest();
    redraw(rerender);
    expect(await screen.findByText("Checked fine")).toBeTruthy();
  });
});

describe("the dialog when a read does not answer", () => {
  it("stays open on the last report, and never opens by itself", async () => {
    state.health = held();
    const { rerender } = renderTarget();
    showTheList()!.focus();
    fireEvent.click(showTheList()!);
    await screen.findByRole("dialog");
    state.health = notAnswered;
    redraw(rerender);
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getAllByText("Changed").length).toBeGreaterThan(0);
    fireEvent.click(within(dialog).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    // Closing it never drops focus to <body>: the row stays until the next report (PR 282 fix round 2).
    await waitFor(() => expect(document.activeElement).toBe(showTheList()));
    state.health = held();
    redraw(rerender);
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

// PR 282 fix round 3: what the notice and the row keep between reads is state, never a ref written while
// rendering (React: refs are not read or written during render). The one ref left is focus, set in an effect.
describe("what VersionCheck keeps between reads", () => {
  it("writes no ref while rendering", async () => {
    const { readFileSync } = await import("node:fs");
    const { resolve } = await import("node:path");
    const src = readFileSync(resolve(__dirname, "../VersionCheck.tsx"), "utf8");
    expect(src).not.toMatch(/\.current\s*=[^=]/);
  });
});
