import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import { MEMBER, uncheckedLine, type Reader } from "@/components/results/copy";
import * as copy from "@/components/targets/versionCopy";
import { describeDrain } from "@/lib/drain-outcome";

/**
 * The copy guide's section 19 block for a system that changed under its add-on (slice 9h) and what
 * the system page says: the notice, the functions row, its button, the dialog, the list and the
 * outcome. If one moves the other fails.
 */
const guide = readFileSync(resolve(__dirname, "../../../../openspec/changes/plain-language-copy/design.md"), "utf8");
const block = guide.slice(guide.indexOf("### When a system changed under its add-on"));
const rows = block
  .split("\n")
  .filter((line) => line.startsWith("| ") && !line.startsWith("| Where"))
  .map((line) => line.split("|").slice(1, -1).map((cell) => cell.trim()) as [string, string]);
/** The nth row named `where` ("The same: body" names one row per notice). */
const cellOf = (where: string, nth = 0) => {
  const cell = rows.filter(([w]) => w === where)[nth]?.[1];
  if (cell === undefined) throw new Error(`the guide has no row "${where}"`);
  return cell;
};

const fill = (s: string) =>
  s
    .replaceAll("{product}", "TrueNAS")
    .replaceAll("{version}", "26.04.0")
    .replaceAll("{system}", "Ringside NAS")
    .replaceAll("{m}", "2")
    .replaceAll("{t}", "12")
    .replaceAll("{k}", "3")
    .replaceAll("{n}", "5");
/** A row's words: the main form, and the "(One: …)" form when it has one. */
const says = (where: string, nth = 0) => {
  const cell = cellOf(where, nth);
  const [, main, one] = /^(.*?)(?: \((?:One|One person): (.*)\))?$/.exec(cell) ?? [];
  return { main: fill(main), one: one && fill(one) };
};

const base = { product: "TrueNAS", version: "26.04.0", system: "Ringside NAS", changed: 2 } as const;
const OPERATOR: Reader = { audience: "operator", person: "" };

describe("section 19's block for a system that changed under its add-on", () => {
  it("is in the guide", () => expect(rows.length).toBeGreaterThan(20));

  it("words the notice with nobody waiting", () => {
    const n = copy.versionNotice({ ...base, auto: true });
    expect(n.title).toBe(says("The notice, nobody waiting: title").main);
    expect(n.body).toBe(says("The same: body").main);
    expect(n.next).toBe(says("The same: next").main);
    const one = copy.versionNotice({ ...base, changed: 1, auto: true });
    expect(one.title).toBe(says("The notice, nobody waiting: title").one);
    expect(one.body).toContain(says("The same: body").one!);
  });

  it("words the notice with revocations waiting, the people first", () => {
    const n = copy.versionNotice({ ...base, people: 3, auto: true });
    expect(n.tone).toBe("danger");
    expect(n.title).toBe(says("The notice, revocations waiting: title").main);
    expect(copy.versionNotice({ ...base, people: 1, auto: true }).title).toBe(says("The notice, revocations waiting: title").one);
    expect(copy.versionNotice({ ...base, people: 3, auto: true }).next).toBe(says("The same: next, the background drain on").main);
    expect(copy.versionNotice({ ...base, people: 3, auto: false }).next).toBe(says("The same: next, the drain off").main);
    expect(copy.versionNotice({ ...base, people: 3, auto: null }).next).toBe(says("The same: next, not known yet whether the drain is on").main);
  });

  it("words the people's body, answered and not", () => {
    const people = says("The same: body", 1);
    expect(copy.versionNotice({ ...base, people: 3, auto: true }).body).toBe(people.main);
    expect(copy.versionNotice({ ...base, people: 1, auto: true }).body).toContain(people.one!);
    const quiet = says("The same: body, when the add-on did not answer this read");
    expect(copy.versionNotice({ system: "Ringside NAS", people: 3, auto: true }).body).toBe(quiet.main);
    expect(copy.versionNotice({ system: "Ringside NAS", people: 1, auto: true }).body).toBe(quiet.one);
  });

  it("words Read again's lines and the outcome", () => {
    expect(copy.readingNow("Ringside NAS")).toBe(says("Beside it, while it runs").main);
    expect(copy.stillHeld("TrueNAS", 2)).toBe(says("Beside it, still held").main);
    expect(copy.stillHeld("TrueNAS", 1)).toContain(says("Beside it, still held").one!);
    const cleared = copy.clearedOutcome("TrueNAS", "26.04.0", true);
    expect(`${cleared.word} · ${cleared.message} · ${cleared.next}`).toBe(says("The seat, after Read again found nothing held: word, sentence, step").main);
    expect(copy.clearedOutcome("TrueNAS", "26.04.0", false).next).toBe(says("The same: step, the drain off").main);
    expect(copy.clearedOutcome("TrueNAS", "26.04.0", null).next).toBe(says("The same: step, not known yet whether the drain is on").main);
  });

  it("words the reach card while unread", () => {
    expect(`${copy.stillChecking("TrueNAS")} · ${copy.stillCheckingWhy("TrueNAS")}`).toBe(says("The reach card, `unread`: label, then sentence").main);
    expect(`${copy.cannotCheck("TrueNAS")} · ${copy.cannotCheckWhy("{time}")}`).toBe(says("The same, once the send has halted (30 minutes): label, then sentence").main);
  });

  it("words the functions row, its button and the dialog", () => {
    expect(`${copy.FUNCTIONS} · 12 · ${copy.changedOf(2, 12)} · ${copy.NOT_CHECKED_YET}`).toBe(says("The functions row: label; seat at rest, held, `unread`").main);
    expect(`**${copy.SHOW_THE_LIST}**`).toBe(says("The functions row's button, the same words in every state").main);
    expect(copy.FUNCTIONS).toBe(says("The dialog: title").main);
    expect(copy.dialogLede({ ...base, held: false })).toBe(says("The dialog: lede, nothing held").main);
    expect(copy.dialogLede({ ...base, held: true })).toBe(says("The dialog: lede, held").main);
    expect(copy.dialogLede({ ...base, changed: 1, held: true })).toBe(says("The dialog: lede, held").one);
    const people = says("The dialog: lede, held, revocations waiting");
    expect(copy.dialogLede({ ...base, people: 3, held: true })).toBe(`${people.main.replace(" Then the held lede, unchanged.", "")} ${says("The dialog: lede, held").main}`);
    expect(`**${copy.CLOSE}**`).toBe(says("The dialog: its control").main);
    expect(cellOf("The dialog: its note")).toContain(`${copy.checkedAt("{when}")} Then`);
  });

  it("words the list", () => {
    expect(`${copy.EFFECT.read} · ${copy.EFFECT.write}`).toBe(says("The list, per function: the kind").main);
    const verdict = says("The list, per function: the verdict").main;
    expect(verdict).toContain(copy.VERDICT.unchanged);
    expect(verdict).toContain(`${copy.VERDICT.changed}, then`);
    expect(verdict).toContain(`${copy.VERDICT.missing}, then: ${copy.missingWhy("TrueNAS")}`);
    expect(cellOf("The list, a changed function that holds work")).toBe(`${copy.heldBecause(["{the operations' labels as What it can do says them, A to Z}"])}`);
    expect(copy.waitOnIt(5)).toBe(says("The list, a changed or missing function that waiting changes need: its own line, last").main.replace(" Never drawn for none.", ""));
    expect(copy.waitOnIt(1)).toBe(says("The list, a changed or missing function that waiting changes need: its own line, last").one);
    expect(copy.caption("TrueNAS")).toBe(says("The list's caption").main);
  });

  it("words an unchecked read for an operator and a member", () => {
    expect(uncheckedLine("TrueNAS", "Ringside NAS", OPERATOR)).toBe(says("A read marked `unchecked`, to an operator (the read strip; no control)").main);
    expect(uncheckedLine("TrueNAS", "Ringside NAS", MEMBER)).toBe(says("The same, to a member").main);
  });

  // Keyed on the rows' `held_by` (`held`): the hold is per change and never halts a pass (§14).
  it("words the send summary's held changes through sendsNext", () => {
    const held = (auto: boolean) =>
      describeDrain(
        { applied: 1, failed: 0, requeued: 5, held: 5, errored: 0, halted: false, passes: [{ target: "ringside", applied: 0, failed: 0, requeued: 5, held: 5, errored: 0, halted: false, abandoned: 0 }, { target: "zitadel", applied: 1, failed: 0, requeued: 0, errored: 0, abandoned: 0, halted: false }] },
        (t) => (t === "zitadel" ? "Zitadel" : "Ringside NAS"),
        auto,
      );
    expect(held(true).detail).toBe(`${says("The send summary, rows held for the hold: the detail").main} ${says("The same: the step, the drain on (held rows send themselves at their next try, `not_before`; one sentence after every held and unanswered line of the send)").main}`);
    expect(held(false).detail).toBe(`${says("The send summary, rows held for the hold: the detail").main} ${says("The same: the step, the drain off, or a change held for you").main}`);
    expect(held(true).message).toBe("1 sent · 5 to be sent again.");
  });

  it("is said in plain words (no em dash, no exclamation, nothing refused)", () => {
    const said = [
      copy.versionNotice({ ...base, people: 3, auto: true }),
      copy.versionNotice({ ...base, auto: false }),
    ].flatMap((n) => [n.title, n.body, n.next]);
    for (const s of said) expect(s).not.toMatch(/[—!]|refused/i);
  });
});
