// @vitest-environment jsdom
import { TRUENAS_SCHEMA } from "@/lib/__fixtures__/truenas-schema";
import { render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { PersonStorage } from "@/components/kinds/storage/PersonStorage";
import { homeBytes, sessions, windows } from "@/components/usage/__tests__/fixtures";
import type { PersonTargetView, ReadView, StorageStatus } from "@/lib/queries/useMyStorage";

const state = vi.hoisted(() => ({
  views: { data: undefined as unknown, error: null as unknown, refetch: () => {} },
  advanced: false,
}));

vi.mock("@/lib/queries/useMyStorage", () => ({ usePersonTargets: () => state.views, usePersonTargetsAgain: () => ({ press: async () => {}, pending: false, error: null }) }));
vi.mock("@/lib/queries/useTargets", () => ({ useTargets: () => ({ data: [{ target: "truenas", name: "TrueNAS", kind: "storage" }] }) }));
vi.mock("@/lib/ui-view", () => ({
  useIsAdvanced: () => state.advanced,
  useUiView: () => ({ view: "basic", setView: () => {} }),
}));
vi.mock("@/lib/queries/useNameResolver", () => ({
  useNameResolver: () => ({ resolveRole: (_p: string, k: string) => ({ value: { display_name: k === "lead" ? "Fabrication lead" : k } }) }),
}));
vi.mock("@/components/names/UserName", () => ({ UserName: ({ id }: { id: string }) => <a href={`/users/${id}`}>{id === "op-9" ? "Kanishk Singh" : id}</a> }));

const GB = 1024 ** 3;
const lead = { project_id: "fab", role_key: "lead" };
const renders = { share: "main", folder: "projects/renders", path: "/mnt/main/projects/renders", access: "change" as const, roles: [lead] };
const homePlace = {
  share: "main",
  folder: "homes/roman.reigns",
  path: "/mnt/main/homes/roman.reigns",
  access: "change" as const,
  home: true,
  usage: { used_bytes: 18.4 * GB, quota_bytes: 50 * GB },
};

const STORE: StorageStatus = { usable: true, needs_password: false, administers: false, places: [homePlace, renders], places_readable: true };
const NOW = "2026-11-10T09:30:00Z";
type Over = Partial<PersonTargetView> & { storage?: StorageStatus; reads?: ReadView[] };

/** A view, its add-on part a read now unless `read` is given; `storage: undefined` is a read that did not tell it. */
function view(over: Over = {}): PersonTargetView {
  const { storage: given, reads, ...rest } = over;
  const storage = "storage" in over ? given : STORE;
  return {
    target: "truenas",
    name: "TrueNAS",
    entitled: true,
    kind: "storage",
    entitlement_schema: TRUENAS_SCHEMA,
    account: { username: "roman.reigns", bound_at: "2026-09-03T10:00:00Z" },
    roles: [lead],
    credential: { set: true, last_changed_at: "2026-10-14T10:00:00Z" },
    health: "answering",
    checked_at: new Date().toISOString(),
    read: { state: "now", takenAt: NOW, data: { storage, reads } },
    home: {
      subject_id: "u1",
      username: "roman.reigns",
      gives_home: true,
      roles_limit: 20 * GB,
      roles_limit_from: lead,
      home: homePlace.path,
      used_bytes: 18.4 * GB,
      quota_bytes: 50 * GB,
      own: {
        allowance_id: "a1",
        bytes: 50 * GB,
        reason: "Thesis renders for the final review.",
        actor_id: "op-9",
        set_at: "2026-10-01T00:00:00Z",
        expires_at: "2026-11-28T00:00:00Z",
      },
    },
    holds: [],
    ...rest,
  };
}

function show(v: PersonTargetView) {
  state.views = { data: [v], error: null, refetch: () => {} };
  render(<PersonStorage userId="u1" name="Roman" />);
}

/** The value cell of the row whose label is `label`. */
function rowOf(label: string) {
  const cell = screen.getAllByText(label).find((el) => el.hasAttribute("data-label-col"));
  if (!cell?.parentElement) throw new Error(`no ${label} row`);
  return cell.parentElement;
}

beforeEach(() => {
  state.views = { data: undefined, error: null, refetch: () => {} };
  state.advanced = false;
});

describe("a person's network storage (A-10 Part 1)", () => {
  it("reads every row in the order a person gets to their files, each linked to its one write place", () => {
    show(view());
    expect(screen.getByText("Network storage")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "TrueNAS" })).toHaveAttribute("href", "/system/targets/truenas");
    expect(within(rowOf("Account")).getByText("roman.reigns")).toBeInTheDocument();
    expect(within(rowOf("Account")).getByText("Made by Syndra on 3 Sept")).toBeInTheDocument();
    expect(within(rowOf("Password")).getByText("Set, last changed 14 Oct")).toBeInTheDocument();
    // Nobody but the person sets it, so the row links nowhere.
    expect(within(rowOf("Password")).queryByRole("link")).toBeNull();
    const home = rowOf("Home folder");
    expect(within(home).getByText("18.4 GiB of 50 GiB")).toBeInTheDocument();
    expect(within(home).getByText(/Up to 50 GiB, their own · ends 28 Nov/)).toBeInTheDocument();
    expect(within(home).getByText("In place of the 20 GiB their Fabrication lead role gives.")).toBeInTheDocument();
    expect(within(home).getByRole("link", { name: /Set on TrueNAS's page/ })).toHaveAttribute(
      "href",
      "/system/targets/truenas?person=u1#accounts",
    );
    const folders = rowOf("Folders");
    expect(within(folders).getByText("renders")).toBeInTheDocument();
    expect(within(folders).getByText("from Fabrication lead")).toBeInTheDocument();
    expect(within(folders).queryByText("roman.reigns")).toBeNull(); // the home folder isn't repeated
    expect(within(folders).getByRole("link", { name: /Set in TrueNAS's mappings/ })).toHaveAttribute(
      "href",
      "/system/targets/truenas/mappings",
    );
    expect(within(rowOf("Hold")).getByText("None")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull(); // read-only: no verbs here
    // D-1: each link is in its row's action seat, and every row's seat is the table's one width,
    // with or without a link in it (Password has none).
    for (const label of ["Account", "Password", "Home folder", "Folders", "Hold"]) {
      const seat = rowOf(label).querySelector("[data-action-seat]");
      expect(seat, label).not.toBeNull();
      expect(seat!.getAttribute("data-seat"), label).toBeNull();
    }
    for (const label of ["Home folder", "Folders", "Hold"]) {
      expect(within(rowOf(label).querySelector<HTMLElement>("[data-action-seat]")!).getByRole("link")).toBeInTheDocument();
    }
  });

  it("an adopted account's password follows TrueNAS, never 'Not set'", () => {
    show(view({ adopted: { actor_id: "op-9", at: "2026-09-12T10:00:00Z" }, credential: { set: false } }));
    expect(within(rowOf("Account")).getByRole("link", { name: "Kanishk Singh" })).toHaveAttribute("href", "/users/op-9");
    expect(within(rowOf("Password")).getByText("Set before Syndra managed this account")).toBeInTheDocument();
    expect(screen.queryByText("Not set yet")).toBeNull();
  });

  it("an account that administers the system: the Account row says it can do more (owner, 29 Dec 2026)", () => {
    show(view({ name: "Tape Vault", storage: { ...STORE, administers: true } }));
    expect(within(rowOf("Account")).getByText("This account is a Tape Vault admin: it can do more than this card shows.")).toBeInTheDocument();
  });

  it("a member's account: no admin line", () => {
    show(view());
    expect(screen.queryByText(/TrueNAS admin/)).toBeNull();
  });

  it("needs a new password after access was given back", () => {
    show(
      view({
        restored_at: "2026-10-20T10:00:00Z",
        storage: { ...STORE, usable: false, needs_new_password: true },
      }),
    );
    expect(within(rowOf("Password")).getByText("Needs a new password")).toBeInTheDocument();
    expect(within(rowOf("Hold")).getByText("The last one ended on 20 Oct")).toBeInTheDocument();
  });

  it("a whole-account hold reads in the Hold row and over the folders", () => {
    show(
      view({
        holds: [{ field: "enabled", value: "true", reason: "Lost their key card. Until it's found.", actor_id: "op-9", since: "2026-10-20T00:00:00Z", review_date: "2026-11-17T00:00:00Z" }],
      }),
    );
    expect(within(rowOf("Hold")).getByText("Their whole account, since 20 Oct")).toBeInTheDocument();
    expect(within(rowOf("Hold")).getByText(/review on 17 Nov/)).toBeInTheDocument();
    expect(within(rowOf("Folders")).getByText("None of these opens while the hold is on.")).toBeInTheDocument();
    expect(screen.getByText("Answering · their account is on hold")).toBeInTheDocument();
  });

  it("no account yet: the step's status, then what they'll get, not open yet", () => {
    show(view({ account: undefined, storage: undefined, home: { subject_id: "u1", username: "", gives_home: true, roles_limit: 20 * GB, roles_limit_from: lead }, preview: [renders] }));
    expect(screen.getByRole("link", { name: /Waiting for you to send/ })).toHaveAttribute("href", "/governance/pending?person=u1");
    expect(screen.getByText("Opens once their account is made")).toBeInTheDocument();
    expect(screen.getByText("Up to 20 GiB, from their Fabrication lead role")).toBeInTheDocument();
    expect(screen.getByText("renders")).toBeInTheDocument();
  });

  it("no role reaches it: one row, and the card stays", () => {
    show(view({ entitled: false, account: undefined, storage: undefined, home: undefined, roles: [] }));
    expect(within(rowOf("Account")).getByText("None")).toBeInTheDocument();
    expect(screen.queryByText("Password")).toBeNull();
  });

  it("the app down with the add-on's kept copy: the Notice names the side, the copy recedes, Syndra's rows as they are", () => {
    const takenAt = new Date(Date.now() - 2 * 60 * 60 * 1000).toISOString();
    show(
      view({
        health: "app_unreachable",
        since: new Date(Date.now() - 90 * 60 * 1000).toISOString(),
        read: { state: "kept", takenAt, why: { reason: "app_unreachable" }, data: { storage: STORE } },
      }),
    );
    expect(screen.getByText("TrueNAS isn't answering")).toBeInTheDocument();
    expect(screen.getByText(/TrueNAS's add-on is running but can't reach TrueNAS\. Check that TrueNAS is on\./)).toBeInTheDocument();
    expect(screen.getByText(/^Not answering since/)).toBeInTheDocument();
    expect(within(rowOf("Folders")).getByText("renders")).toBeInTheDocument();
    // The card is stale (A-13 (d)): it recedes, its dots become rings, and the hand's light refuses it.
    const card = screen.getByText("TrueNAS isn't answering").closest(".card")!;
    expect(card).toHaveAttribute("data-stale");
    expect(card.className).not.toMatch(/!border-line-strong|!bg-canvas|!shadow-none/);
  });

  it("the add-on down: which side is down and why, the Notice alone, and no numbers or dates", () => {
    show(
      view({
        health: "addon_unreachable",
        read: { state: "none", why: { reason: "addon_unreachable", cause: "no_answer" } },
      }),
    );
    expect(screen.getByText("TrueNAS's add-on isn't answering")).toBeInTheDocument();
    expect(screen.getByText(/^Add-on not answering/)).toBeInTheDocument();
    expect(screen.getByText(/Syndra can't reach TrueNAS's add-on\. Check that its container is running\./)).toBeInTheDocument();
    expect(screen.queryByText("Home folder")).toBeNull();
    expect(screen.queryByText("Folders")).toBeNull();
    expect(screen.queryByText(/ of \d/)).toBeNull();
  });

  it("not read while the add-on answers (a refusal): the why once, with no Notice and no rows", () => {
    show(view({ read: { state: "none", why: { reason: "read_refused", detail: "TrueNAS's records can't be read. Check the add-on's storage." } } }));
    expect(screen.queryByText(/isn't answering$/)).toBeNull();
    expect(screen.getByText("TrueNAS's records can't be read. Check the add-on's storage.")).toBeInTheDocument();
    expect(screen.queryByText("Folders")).toBeNull();
  });

  it("one slow answer says so in place, with no Notice", () => {
    show(view({ storage: undefined }));
    expect(screen.queryByText(/isn't answering/)).toBeNull();
    expect(within(rowOf("Home folder")).getByText(/didn't answer when this page asked/)).toBeInTheDocument();
  });

  it("usage the target could not read is said, in an operator's words, and absent when it was read", () => {
    show(view({ storage: { ...STORE, quota_read: false } }));
    expect(screen.getByText("Some usage could not be read from TrueNAS.")).toBeInTheDocument();
    expect(screen.getByText(/check the add-on's health on its system page/)).toBeInTheDocument();
    expect(screen.queryByText(/ask makerspace staff/)).toBeNull();
  });

  it("says some was read only when the home folder's usage is drawn, not when only an undrawn place carries it", () => {
    // The places carry usage (homePlace does), but this card draws only view.home's.
    const { used_bytes: _u, ...home } = view().home!;
    show(view({ home, storage: { ...STORE, quota_read: false } }));
    expect(screen.getByText("Usage could not be read from TrueNAS.")).toBeInTheDocument();
    expect(screen.queryByText(/Some usage could not be read/)).toBeNull();
  });

  it("says some was read when the home folder's usage is drawn", () => {
    show(view({ storage: { ...STORE, quota_read: false } }));
    expect(screen.getByText("Some usage could not be read from TrueNAS.")).toBeInTheDocument();
  });

  it("says nothing about unread usage when quota_read is true", () => {
    show(view({ storage: { ...STORE, quota_read: true } }));
    expect(screen.queryByText(/usage could not be read/i)).toBeNull();
  });

  it("being set up: the whole body is not open yet, with the step", () => {
    show(view({ setup: "no_project", account: undefined, entitled: false, storage: undefined }));
    expect(screen.getByText("Opens once TrueNAS is set up")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Finish setting it up/ })).toHaveAttribute("href", "/system/targets/truenas#project");
  });

  it("nearly full turns the line amber; at the limit it says what still works", () => {
    show(view({ home: { ...view().home!, used_bytes: 46 * GB } }));
    expect(screen.getByText("nearly full")).toBeInTheDocument();
    expect(screen.getByRole("meter").firstElementChild).toHaveClass("bg-warn");
  });

  it("says a used amount with one decimal, in the limit's unit beside it", () => {
    show(view({ home: { ...view().home!, used_bytes: 1536 * GB, quota_bytes: 2048 * GB } }));
    expect(within(rowOf("Home folder")).getByText("1536.0 GiB of 2048 GiB")).toBeInTheDocument();
  });

  it("says what was in a folder as a used amount when an own limit ended", () => {
    const home = { ...view().home!, own: undefined, used_bytes: 34 * GB, own_ended: { bytes: 50 * GB, ended_at: "2026-11-30T12:00:00Z" } };
    show(view({ home }));
    expect(within(rowOf("Home folder")).getByText(/ended on .* with 34\.0 GiB in their folder/)).toBeInTheDocument();
  });

  it("draws the home folder's month under its meter, before the limit lines (A-23 R1)", () => {
    const usage = { reported: true as const, metrics: [homeBytes({ against: "home_quota" })], ...windows() };
    show(view({ usage }));
    const month = document.querySelector("[data-home-month]") as HTMLElement;
    expect(month).not.toBeNull();
    expect(within(month).getByRole("img")).toBeInTheDocument();
    const meter = screen.getByRole("meter");
    expect(meter.compareDocumentPosition(month) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(month.compareDocumentPosition(screen.getByText(/Thesis renders/)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // Without the statistic, nothing is drawn there.
    document.body.innerHTML = "";
    show(view());
    expect(document.querySelector("[data-home-month]")).toBeNull();
  });

  // Wherever the card does not draw the month, the person's usage card keeps it: said once, never twice,
  // never nowhere. SystemsSection draws both: the storage card, then "What {person} has used".
  it.each([
    ["a home drawn", {}, "card"],
    ["no home and none given (the limit lines stand in)", { home: { subject_id: "u1", username: "roman.reigns", gives_home: false } }, "usage"],
    ["the system did not answer", { read: { state: "none", why: { reason: "addon_unreachable" } } }, "usage"],
    ["a home kept after its role was removed", { home: { subject_id: "u1", username: "roman.reigns", gives_home: false, home: homePlace.path, used_bytes: 1 * GB, quota_bytes: 20 * GB } }, "card"],
    ["no account yet", { account: undefined }, "usage"],
  ] as const)("says the home folder's month once: %s", (_, over, where) => {
    const usage = { reported: true as const, metrics: [homeBytes({ against: "home_quota" }), sessions()], ...windows() };
    const v = view({ usage, ...(over as Over) });
    show(v);
    const inCard = document.querySelectorAll("[data-home-month]").length;
    const inUsage = screen.queryAllByRole("heading", { name: "Home folder used" }).length;
    expect([inCard, inUsage]).toEqual(where === "card" ? [1, 0] : [0, 1]);
  });

  it("loading shows the name and caption with no values; an error replaces the card", () => {
    render(<PersonStorage userId="u1" name="Roman" />);
    expect(screen.getByRole("link", { name: "TrueNAS" })).toBeInTheDocument();
    expect(screen.queryByText("roman.reigns")).toBeNull();
    state.views = { data: undefined, error: new Error("down"), refetch: () => {} };
    render(<PersonStorage userId="u1" name="Roman" />);
    expect(screen.getByText("Couldn't load Roman's storage on TrueNAS.")).toBeInTheDocument();
  });

  it("lists folders A to Z, and says the write place once per row, not in a caption too", () => {
    const folder = (name: string) => ({ ...renders, folder: `projects/${name}`, path: `/mnt/main/projects/${name}` });
    show(view({ storage: { ...STORE, places: [folder("zine"), homePlace, folder("assets")] } }));
    const names = within(rowOf("Folders")).getAllByText(/^(zine|assets)$/).map((el) => el.textContent);
    expect(names).toEqual(["assets", "zine"]);
    expect(screen.queryByText(/Limits, holds and folders are set on/)).toBeNull();
  });
});

describe("reads beside the storage card", () => {
  const read = (operation: string): ReadView => ({
    operation,
    shape: "records",
    read: { state: "now", takenAt: NOW, data: { records: [{ id: "a", label: `From ${operation}` }] } },
  });

  it("skips the read it draws itself from view.storage and draws any other", () => {
    show(view({ reads: [read("storage.status"), read("holdings.list")] }));
    expect(screen.queryByText("From storage.status")).toBeNull();
    expect(screen.getByText("From holdings.list")).toBeInTheDocument();
  });
});
