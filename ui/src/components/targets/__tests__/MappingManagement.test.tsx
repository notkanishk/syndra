// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { UiViewProvider } from "@/lib/ui-view";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AddMappingButton } from "@/components/targets/AddMappingDialog";
import { MappingManagement } from "@/components/targets/MappingManagement";
import { ApiError } from "@/lib/api-client";
import type { MappingHistory, RoleMapping } from "@/lib/queries/useMappings";
import type { TargetReach } from "@/lib/queries/useTargets";
import { readOf, type WireRead } from "@/lib/queries/read";

/** The wait is said once in its own status region too; these read the line on screen. */
const STATUS = '[role="status"]';

const miss = { value: undefined, resolved: true } as const;

// A role key alone is not an identity — "maker" means nothing without the
// project it belongs to. The resolver stands in for the catalog so ledes and
// labels are checked against the human-readable pair, not the raw key.
vi.mock("@/lib/queries/useNameResolver", () => ({
  useNameResolver: () => ({
    resolveUser: () => miss,
    resolveProject: (id: string) => (id === "pLab" ? { value: { name: "Laser Lab" }, resolved: true } : miss),
    resolveRole: () => miss,
    resolveBundle: () => miss,
  }),
}));

/**
 * §24 — the highest-leverage object in the system, and the ceremony sized to it.
 *
 * The properties under test are the ones that make a mapping edit safe to do
 * routinely: it rehearses first, the blast radius arrives as a refusal rather
 * than a checkbox drawn upfront, a rollback names what it restores, and nothing
 * anywhere claims a change reached the target.
 */

const mapping: RoleMapping = {
  id: "m1",
  target: "truenas",
  project_id: "pLab",
  role_key: "maker",
  field: "group",
  value: "lab_makers",
  created_by: "op_1",
};

const state: {
  mappings: RoleMapping[];
  holders: string[];
  history: MappingHistory;
  rehearsals: Array<{ acknowledgeScope: boolean }>;
  /** Whatever the rehearsal should carry beyond the plan — `value_checked`. */
  rehearsalExtras: Record<string, unknown>;
  /** What the rehearsal should refuse with, if anything. */
  rehearseError?: unknown;
} = {
  mappings: [mapping],
  holders: [],
  history: { target: "truenas", current_version: 0, unpublished_changes: [],
    unpublished: false, versions: [] },
  rehearsals: [],
  rehearsalExtras: {},
};

// What each group opens is read from the system; these tests are about the
// mappings themselves.
const reach = { data: undefined as TargetReach | undefined, arrived: 0, press: (async () => {}) as () => Promise<void> };

const homeSettings = {
  data: { read: { state: "now", taken_at: new Date().toISOString() }, settings: [{ name: "home_root", label: "Where home folders go", value: "", values: [], values_read: true }] } as {
    read: WireRead;
    settings: Array<{ name: string; label: string; value: string; values: string[]; labels?: Record<string, string>; values_read: boolean }>;
  },
};

vi.mock("@/lib/queries/useTargets", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/queries/useTargets")>()),
  useTargetSettings: () => ({ data: readOf(homeSettings.data.read, homeSettings.data), isLoading: false, error: null, refetch: () => {} }),
  useTargets: () => ({ data: [{ target: "truenas", project: { id: "pLab", name: "Laser Lab" } }], isLoading: false, error: null }),
  useMappableValues: () => ({
    data: readOf({ state: "now", taken_at: new Date().toISOString() }, { field: "group", label: "Group", single: false, values: ["lab_makers", "lab_x"], enumerable: true }),
    error: null,
    isLoading: false,
    refetch: () => {},
  }),
  useTargetReach: () => ({ data: reach.data && readOf(reach.data.read, reach.data, reach.arrived || Date.now()), isLoading: false, error: null }),
  useTargetReachAgain: () => ({ press: reach.press, pending: false, error: null }),
}));

vi.mock("@/lib/queries/useMappings", async () => {
  const actual = await vi.importActual<typeof import("@/lib/queries/useMappings")>(
    "@/lib/queries/useMappings",
  );
  return {
    ...actual,
    useMappings: () => ({ data: state.mappings, isLoading: false, error: null, refetch: vi.fn() }),
    useMappingHolders: () => ({
      data: { mapping, holders: state.holders, count: state.holders.length },
      isLoading: false,
    }),
    useMappingHistory: () => ({
      data: state.history,
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    }),
    usePublishMappingVersion: () => ({ mutate: vi.fn(), isPending: false }),
    useRollbackMappingVersion: () => ({ mutate: vi.fn(), isPending: false }),
    rehearseMappingEdit: vi.fn(async (_id: string, _value: string, acknowledgeScope: boolean) => {
      state.rehearsals.push({ acknowledgeScope });
      if (state.rehearseError) throw state.rehearseError;
      return {
        op: "edit_mapping",
        plan_id: "plan_1",
        applied: false,
        outcomes: [
          {
            user_id: "u1",
            name: "Charlotte",
            email: "charlotte@example.org",
            effect: "apply",
            detail: "maker confers group = lab_x on truenas instead of lab_makers.",
          },
        ],
        summary: { total: 1, apply: 1, no_change: 0, blocked: 0, failed: 0, succeeded: 0, queued: 0 },
        ...state.rehearsalExtras,
      };
    }),
    rehearseMappingDelete: vi.fn(async () => ({
      op: "delete_mapping",
      plan_id: "plan_2",
      applied: false,
      outcomes: [],
      summary: { total: 0, apply: 0, no_change: 0, blocked: 0, failed: 0, succeeded: 0, queued: 0 },
    })),
    applyMappingEdit: vi.fn(async () => ({ status: "updated", queued_convergences: 1 })),
    applyMappingDelete: vi.fn(async () => ({ status: "deleted", queued_convergences: 0 })),
  };
});

function renderMappings(view: "basic" | "advanced" = "advanced") {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <UiViewProvider isOperator initialView={view}>
        <MappingManagement target="truenas" />
      </UiViewProvider>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  state.rehearseError = undefined;
  state.mappings = [mapping];
  state.holders = [];
  state.history = { target: "truenas", current_version: 0, unpublished_changes: [],
    unpublished: false, versions: [] };
  state.rehearsals = [];
  state.rehearsalExtras = {};
});

describe("what roles reach a target", () => {
  it("says how many people each mapping moves, beside the mapping", () => {
    state.holders = ["u1", "u2", "u3"];
    renderMappings();

    // The row says what the role gives in words; the field and value are folded.
    expect(screen.getByText("Gives the lab_makers group")).toBeInTheDocument();
    expect(screen.queryByText("group → lab_makers")).toBeNull();
    const row = screen.getByText("Gives the lab_makers group").closest("div") as HTMLElement;
    expect(row.parentElement?.textContent).toMatch(/3 people hold this role/);
    fireEvent.click(screen.getByRole("button", { name: /Technical detail/ }));
    expect(screen.getByText("group → lab_makers")).toBeInTheDocument();
  });

  it("hides a role's ids in Basic, and labels the count of people it moves", () => {
    state.holders = ["u1"];
    renderMappings("basic");
    expect(screen.queryByRole("button", { name: /Technical detail/ })).toBeNull();
    expect(screen.getByText("1 person holds this role")).toBeInTheDocument();
  });

  // The count sits in the "Gives" column, before the Technical fold, which is the row's last part:
  // it never drops to a line of its own, and Basic leaves no empty line or gap at the end.
  it("puts the count with what the role gives, and the Technical fold last", () => {
    state.holders = ["u1", "u2"];
    const advanced = renderMappings();
    const count = document.querySelector("[data-holders]") as HTMLElement;
    const gives = screen.getByText("Gives the lab_makers group");
    expect(count.parentElement).toBe(gives.parentElement);
    const row = count.closest("[data-card-row]") as HTMLElement;
    const fold = screen.getByRole("button", { name: /Technical detail/ }).closest(".unfold") as HTMLElement;
    // The fold is under the row, on a line of its own after it: never inside the row, where the seat comes last.
    expect(row.contains(fold)).toBe(false);
    expect(row.nextElementSibling).toBe(fold);
    advanced.unmount();

    renderMappings("basic");
    const basicRow = (document.querySelector("[data-holders]") as HTMLElement).closest("[data-card-row]") as HTMLElement;
    expect(basicRow.querySelector(".unfold")).toBeNull();
    expect(basicRow.querySelector("[data-action-seat]")).toHaveTextContent("Remove");
  });

  // D-1 §5 #20: three verbs in one wide seat, the same on every row, held or not.
  it("keeps Check for differences, Change and Remove in the wide seat, and the sentence is the detail line", () => {
    state.holders = ["u1"];
    const held = renderMappings();
    const heldSeat = document.querySelector("[data-card-row] [data-action-seat]") as HTMLElement;
    expect(heldSeat).toHaveAttribute("data-seat", "wide");
    for (const name of ["Check for differences", "Change", "Remove"]) {
      expect(heldSeat).toContainElement(screen.getByRole("button", { name }));
    }
    held.unmount();

    state.holders = [];
    renderMappings();
    const emptySeat = document.querySelector("[data-card-row] [data-action-seat]") as HTMLElement;
    expect(emptySeat).toHaveAttribute("data-seat", "wide");
    expect(screen.queryByRole("button", { name: "Check for differences" })).toBeNull();
    expect(emptySeat).toContainElement(screen.getByRole("button", { name: "Remove" }));
    expect(screen.getByText("Nobody holds this role").closest("[data-row-detail]")).not.toBeNull();
  });

  // The cohort is the reason this row can offer a convergence at all: the
  // entitlement endpoints take an explicit list of subjects, and a control that
  // assembled its own would be assembling one nobody reviewed.
  it("offers no convergence for a role nobody holds, and says why", () => {
    state.holders = [];
    renderMappings();

    expect(screen.queryByRole("button", { name: /bring accounts in line/i })).toBeNull();
    // Said once, as the button's reason: no bare "0" in a column of its own, no second sentence.
    expect(screen.getAllByText(/Nobody holds this role/i)).toHaveLength(1);
    expect(document.querySelector("[data-holders]")).toBeNull();
  });

  // "maker" alone is not an identity — the same key means a different role in
  // every other project. The edit and delete dialogs used to say "The role
  // maker currently gives...", naming the key with no project in sight
  // anywhere else in the dialog either.
  it("names the role with its project, not the bare key, when changing a mapping", () => {
    state.holders = ["u1"];
    renderMappings();

    // Changing: the dialog names the role, and the project once, as its own line.
    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    expect(screen.getByText("Change what Maker gives")).toBeInTheDocument();
    expect(screen.getByText("Role in Laser Lab")).toBeInTheDocument();
  });

  // Rehearse-then-apply, through the shared dialog, so an operator who has read
  // a bulk-grant plan already knows where the button is.
  it("rehearses an edit before applying it, and asks unacknowledged first", async () => {
    state.holders = ["u1"];
    renderMappings();

    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    fireEvent.change(screen.getByLabelText("Group on TrueNAS"), { target: { value: "lab_x" } });
    fireEvent.click(screen.getByRole("button", { name: /preview/i }));

    await waitFor(() => expect(state.rehearsals.length).toBeGreaterThan(0));
    // The blast radius is a backend refusal, not a checkbox drawn upfront: the
    // first ask is always unacknowledged, and the ceremony appears only when
    // the backend says the change is bigger than the usual one.
    expect(state.rehearsals[0].acknowledgeScope).toBe(false);
  });
});

describe("version history", () => {
  it("names who published each version and why", () => {
    state.history = {
      target: "truenas",
      current_version: 2,
      unpublished_changes: [],
    unpublished: false,
      versions: [
        {
          version: 2,
          note: "after the laser lab split",
          published_by: "op_7",
          published_at: "2026-08-01T00:00:00Z",
          entries: [{ project_id: "pLab", role_key: "maker", field: "group", value: "lab_makers" }],
        },
      ],
    };
    renderMappings();

    // A rollback target with no reason attached is a guess.
    expect(screen.getByText(/after the laser lab split/)).toBeInTheDocument();
    expect(screen.getByText("Version 2")).toBeInTheDocument();
    expect(screen.getByText("current")).toBeInTheDocument();
  });

  // "Current version 2" is true and misleading when what is live is version 2
  // plus three edits: an operator rolling back from there undoes work that is
  // listed nowhere.
  it("says when the working copy has drifted from the newest version", () => {
    state.history = {
      target: "truenas",
      current_version: 2,
      unpublished_changes: [],
    unpublished: true,
      versions: [
        { version: 2, note: "n", published_by: "op_7", published_at: "2026-08-01T00:00:00Z", entries: [] },
      ],
    };
    renderMappings();

    expect(screen.getAllByText(/unpublished changes/i).length).toBeGreaterThan(0);
  });

  it("acknowledges what a rollback restores before it will run", () => {
    state.history = {
      target: "truenas",
      current_version: 3,
      unpublished_changes: [],
    unpublished: false,
      versions: [
        { version: 3, note: "now", published_by: "op_7", published_at: "2026-08-01T00:00:00Z", entries: [] },
        {
          version: 1,
          note: "before the split",
          published_by: "op_2",
          published_at: "2026-07-01T00:00:00Z",
          entries: [
            { project_id: "pLab", role_key: "maker", field: "group", value: "old_group" },
            { project_id: "pLab", role_key: "lead", field: "group", value: "leads" },
          ],
        },
      ],
    };
    renderMappings();

    fireEvent.click(screen.getAllByRole("button", { name: /roll back to this/i })[0]);

    // It rehearses now, like every other change on this screen. It used to
    // acknowledge a BINDING count instead — an honest number at the time,
    // because no endpoint could tell it how many people the set moved. One can,
    // so the ceremony is the plan and the count is people.
    expect(screen.getByRole("dialog", { name: /Roll back to version 1/i })).toBeTruthy();
    expect(screen.getByText(/any changed one is put back/)).toBeTruthy();
    // And the thing an operator would otherwise not think to check: a rollback
    // reaches the people it takes a mapping AWAY from, not only those it gives
    // one to.
    expect(screen.getByText(/not only those who gain one/)).toBeTruthy();
  });
});

/**
 * The consequence the plan's own numbers cannot state (design M3).
 *
 * A mapping edit moves a group. It does not move what the old group owns, and
 * Syndra has no way to: the files stay owned by the group that owned them, and
 * everybody who moved loses access to them until somebody on the target re-owns
 * them.
 *
 * No count implies that, so it is stated beside the plan rather than left to be
 * discovered afterwards by the thirty-four people it happens to.
 */
describe("changing what a role reaches · the consequence no count implies", () => {
  it("says the old group keeps its files, and names the target that must re-own them", async () => {
    renderMappings();

    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    fireEvent.change(screen.getByLabelText("Group on TrueNAS"), { target: { value: "lab_x" } });
    fireEvent.click(screen.getByRole("button", { name: /preview/i }));

    // On the REVIEW step, beside the plan — it is part of what is being
    // approved, not a caveat about the form that composed it.
    await waitFor(() => expect(screen.getByText(/owns stays with it/)).toBeTruthy());
    expect(screen.getByText(/its owner on TrueNAS/)).toBeTruthy();
    // The group it is leaving, named — "the old group" is not something an
    // operator can check against the NAS.
    expect(screen.getByText("lab_makers")).toBeTruthy();
  });
});

/**
 * Design M4's pair, and the half that would otherwise read as a bug.
 *
 * The value check fails open on everything except a definite no: an unreadable
 * target, a field the add-on cannot enumerate, and an unregistered add-on all
 * pass, because refusing an edit while a NAS reboots would make an outage look
 * like the operator's mistake.
 *
 * That is right, and it was invisible. "Checked and fine" and "nobody could be
 * asked" both arrived as a plain success, so the screen could not tell an
 * operator which of the two it was showing them.
 */
describe("a value the target cannot list", () => {
  it("says the check did not run, and why the edit was allowed through anyway", async () => {
    state.rehearsalExtras = { value_checked: false };
    renderMappings();

    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    fireEvent.change(screen.getByLabelText("Group on TrueNAS"), { target: { value: "lab_x" } });
    fireEvent.click(screen.getByRole("button", { name: /preview/i }));

    await waitFor(() => expect(screen.getByText(/doesn't list its groups, so/)).toBeTruthy());
    expect(screen.getByText(/because nothing could check it/)).toBeTruthy();
    // And it says where the consequence lands instead of here.
    expect(screen.getByText(/waits in Pending changes until somebody fixes it/)).toBeTruthy();
  });

  it("says nothing of the sort when the target answered", async () => {
    state.rehearsalExtras = { value_checked: true };
    renderMappings();

    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    fireEvent.change(screen.getByLabelText("Group on TrueNAS"), { target: { value: "lab_x" } });
    fireEvent.click(screen.getByRole("button", { name: /preview/i }));

    await waitFor(() => expect(screen.getByText(/owns stays with it/)).toBeTruthy());
    expect(screen.queryByText(/doesn't list its groups, so/)).toBeNull();
  });
});

/**
 * A mapping made earlier on a membership the add-on cannot list. Editing it is
 * refused, and the step is the server's: "change what it says above" is false,
 * because nothing typed in the dialog can fix it.
 */
describe("a mapping on a membership the system cannot list", () => {
  it("shows the server's sentence and step, not the default refused step", async () => {
    state.rehearseError = new ApiError(400, {
      error: "VALIDATION_FAILED",
      message: "TrueNAS doesn't list its groups, so Syndra can't check or manage one. Nothing was changed.",
      details: {
        field: "unlistable",
        next: "Ask whoever maintains the TrueNAS add-on to make them listable.",
      },
    });
    renderMappings();

    fireEvent.click(screen.getByRole("button", { name: "Change" }));
    fireEvent.change(screen.getByLabelText("Group on TrueNAS"), { target: { value: "lab_x" } });
    fireEvent.click(screen.getByRole("button", { name: /preview/i }));

    await waitFor(() => expect(screen.getByText(/TrueNAS doesn't list its groups/)).toBeTruthy());
    expect(screen.getByText(/ask whoever maintains the TrueNAS add-on/i)).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/Change what it says above/);
    expect(document.body.textContent).not.toMatch(/addon:/);
  });
});

/**
 * One publish control, and it enforces what it says.
 *
 * The band and the history panel both owned a note field and a Publish button.
 * Two of each on one screen is two things that can disagree, and they did: the
 * panel refused a blank note and the band published with one. A reader working
 * out which is authoritative has already lost.
 *
 * The note is the only record of why a set was the right one, and its whole
 * reader is somebody months later deciding whether to roll back to it. A blank
 * one makes the version a date with no argument.
 */
describe("publishing a version", () => {
  it("is offered in one place, not two", () => {
    state.history = {
      target: "truenas",
      current_version: 0,
      unpublished_changes: [],
    unpublished: true,
      versions: [],
    };
    renderMappings();

    expect(screen.queryAllByRole("button", { name: /^Publish/ })).toHaveLength(0);
    expect(screen.queryAllByPlaceholderText(/Why this set is the one to keep/)).toHaveLength(0);
  });
});

// A-02 §3/§4: each row says what its group opens, read from the system's
// folder permissions; a group that opens nothing is said in amber; the read's
// age is said once, and a last-known read dims the lines, not the mapping.
describe("what each group opens", () => {
  it("lists the places under the row, or says it opens nothing", () => {
    state.holders = ["u1", "u2"];
    reach.data = {
      read: { state: "now", taken_at: new Date().toISOString() },
      groups: { lab_makers: [{ share: "main", folder: "waddle_share", path: "/mnt/p/main/waddle_share", access: "change" }] },
    };
    const { unmount } = renderMappings();
    expect(screen.getByText("main › waddle_share")).toBeInTheDocument();
    expect(screen.getByText("can change files")).toBeInTheDocument();
    expect(screen.getByText(/read from TrueNAS's folder permissions/)).toBeInTheDocument();
    unmount();

    reach.data = { read: { state: "kept", reason: "cached", taken_at: new Date(Date.now() - 3 * 60_000).toISOString() }, groups: { lab_makers: [] } };
    renderMappings();
    expect(screen.getByText(/Opens nothing yet\. No folder on TrueNAS gives lab_makers anything/)).toBeInTheDocument();
    expect(screen.getByText("What each group opens was read 3 min ago")).toBeInTheDocument();
  });

  // Feature freshness: a copy, or a read moments ago, has the one Read again.
  it("offers Read again on a copy, and counts down a read that was refused with nothing kept", () => {
    reach.press = vi.fn(async () => {});
    reach.data = { read: { state: "kept", reason: "cached", taken_at: new Date(Date.now() - 3 * 60_000).toISOString() }, groups: { lab_makers: [] } };
    const { unmount } = renderMappings();
    expect(screen.getByText("What each group opens was read 3 min ago")).toBeInTheDocument();
    // One freshness line, from one source: the header does not say it a second, different way.
    expect(screen.queryByText(/folder permissions/)).toBeNull();
    expect(screen.getAllByText(/What each group opens/)).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "Read again" }));
    expect(reach.press).toHaveBeenCalledTimes(1);
    unmount();

    reach.data = { read: { state: "none", reason: "cooldown", retry_after: 20 } };
    renderMappings();
    expect(screen.getByText("TrueNAS was read moments ago; you can read again in 20 s", { ignore: STATUS })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Read again" })).toHaveAttribute("aria-disabled", "true");
    reach.data = undefined;
  });

  // A press answered 200 carries the cooldown in the data: the reader's own, so amber, and counted from when it arrived.
  it("draws a cooldown in the reach amber, with or without a copy, and keeps its count across a remount", () => {
    vi.useFakeTimers();
    const dot = () => document.querySelector("[data-freshness-dot]") as HTMLElement;
    reach.arrived = Date.now();
    reach.data = { read: { state: "kept", reason: "cooldown", retry_after: 30, taken_at: new Date(Date.now() - 3 * 60_000).toISOString() }, groups: { lab_makers: [] } };
    renderMappings().unmount();
    act(() => void vi.advanceTimersByTime(12_000));
    const copy = renderMappings();
    expect(screen.getByText(/you can read again in 18 s/, { ignore: STATUS })).toBeInTheDocument();
    expect(dot().className).toContain("bg-warn");
    copy.unmount();
    reach.data = { read: { state: "none", reason: "cooldown", retry_after: 30 } };
    renderMappings();
    // Nothing read: the amber ring a reading that is neither healthy nor broken wears.
    expect(dot().className).toMatch(/warn/);
    reach.data = undefined;
    reach.arrived = 0;
    vi.useRealTimers();
  });

  it("says why nothing was read rather than drawing nothing", () => {
    reach.data = { read: { state: "none", reason: "addon_unreachable", cause: "no_answer" } };
    renderMappings();
    expect(screen.getByText(/Syndra can't reach TrueNAS's add-on\. Check that its container is running/)).toBeInTheDocument();
    expect(screen.queryByText(/Opens nothing/)).toBeNull();
    expect(screen.queryByText(/folder permissions/)).toBeNull();
    reach.data = undefined;
  });
});

// A-03 §2: the role's home folder and limit are rows of their own in the store,
// shown here read-only as the role's home line, never as rows of their own.
describe("a role's home line", () => {
  it("reads the home folder and its limit under the role, set in the dialog", () => {
    state.holders = [];
    state.mappings = [
      mapping,
      { ...mapping, id: "m2", field: "home", value: "true" },
      { ...mapping, id: "m3", field: "home_quota", value: "21474836480" },
    ];
    homeSettings.data = {
      read: { state: "now", taken_at: new Date().toISOString() },
      settings: [
        {
          name: "home_root",
          label: "Where home folders go",
          value: "/mnt/p/main/home_dir",
          values: [],
          labels: { "/mnt/p/main/home_dir": "main › home_dir" },
          values_read: true,
        },
      ],
    };
    renderMappings();
    expect(screen.getByText(/Home folder, up to 20 GiB/).textContent).toBe("Home folder, up to 20 GiB, in main › home_dir");
    expect(screen.queryByText(/home_quota →/)).toBeNull();
    expect(screen.getAllByRole("button", { name: "Change" })).toHaveLength(1);
    state.mappings = [mapping];
  });
});

// Whether the system's accepted description has been read; the "not read yet" tests turn it off.
const schemaState = vi.hoisted(() => ({ read: true, loading: false, error: null as unknown, refetch: vi.fn() }));
vi.mock("@/lib/queries/useFieldSchema", async () => {
  const m = (await import("@/lib/__fixtures__/field-schema-mock")).fieldSchemaMock;
  return {
    ...m,
    useFieldSchema: () => (schemaState.read ? m.useFieldSchema() : undefined),
    useFieldSchemaState: () => (schemaState.read ? m.useFieldSchemaState() : { schema: undefined, loading: schemaState.loading, error: schemaState.error, refetch: schemaState.refetch }),
    useMappingFields: () => (schemaState.read ? m.useMappingFields() : {}),
  };
});

describe("a system whose description has not been read", () => {
  beforeEach(() => {
    schemaState.read = false;
    schemaState.loading = false;
    schemaState.error = null;
    schemaState.refetch.mockClear();
  });
  afterEach(() => {
    schemaState.read = true;
  });

  it("says not read yet, with its next step, and draws no mappings from a guess", () => {
    renderMappings();
    expect(screen.getByText("Syndra has not read TrueNAS's fields yet")).toBeInTheDocument();
    expect(screen.getByText(/This fills in once TrueNAS answers/)).toBeInTheDocument();
    expect(screen.queryByText("lab_makers")).toBeNull();
    expect(screen.queryByText(/Add (a|the first) mapping/)).toBeNull();
  });

  it("says nothing of not-read while the roster is still being asked", () => {
    schemaState.loading = true;
    renderMappings();
    expect(screen.queryByText("Syndra has not read TrueNAS's fields yet")).toBeNull();
    expect(screen.queryByText("lab_makers")).toBeNull();
  });

  it("a failed read is the failed-read state with Try again, never 'not read yet'", () => {
    schemaState.error = new Error("roster down");
    renderMappings();
    expect(screen.getByText("TrueNAS's fields could not be read")).toBeInTheDocument();
    expect(screen.queryByText("Syndra has not read TrueNAS's fields yet")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(schemaState.refetch).toHaveBeenCalledTimes(1);
  });

  it("disables Add a mapping, with the reason", () => {
    render(<AddMappingButton target="truenas" first={false} />);
    expect((screen.getByText("Add a mapping").closest("button") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/has not read TrueNAS's fields yet/)).toBeInTheDocument();
  });

  it("says why while reading and after a failed read, in different words", () => {
    schemaState.loading = true;
    const { unmount } = render(<AddMappingButton target="truenas" first={false} />);
    expect(screen.getByText(/still reading TrueNAS's fields/)).toBeInTheDocument();
    unmount();
    schemaState.loading = false;
    schemaState.error = new Error("down");
    render(<AddMappingButton target="truenas" first={false} />);
    expect(screen.getByText(/could not read TrueNAS's fields/)).toBeInTheDocument();
  });
});
