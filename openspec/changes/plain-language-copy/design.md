# Plain-language copy — the writing guide

Every sentence Syndra shows is read by someone who runs a makerspace, or by
someone who wants to use one. Neither has studied identity management, and
neither should have to. This document is the rule for all text in the product:
what it is for, how it sounds, which words it uses, and what every page,
action and message must contain.

It is a contract, not advice. `ui/src/components/ui/__tests__/plain-language.test.ts`
checks the parts of it a machine can check. The rest is checked in review by
reading the sentence aloud to somebody who does not work here.

---

## 1. Who is reading

**Makerspace staff.** They run an academic makerspace at a university. They
know what an identity provider is, they can name every product in their own
rack, and they configured most of it. Write for a competent colleague: they
do not need *token* explained, and a sentence that explains it anyway costs
them a clause and tells them you assumed otherwise.

What they cannot know from experience is the vocabulary **this product
invented** — a cascade, the outbox, a merge finding, a log anchor, what
Syndra means by adopting an account. Those are not difficult, they are
simply local, and the only place they are ever explained is here.

**Members.** Students, faculty, visiting researchers. They come to see what
they can use, to ask for more, and to reach storage. They may open Syndra
twice a term, and they are not administrators of anything. They get the plain
register — but they get the real names of the systems they actually use, TrueNAS
and Zitadel among them, because a student who cannot mount a share is going to
type the product's name into a search box, not "the network storage server".

**The person who runs the server.** One or two people. Text for them is
marked as theirs — *for whoever runs the Syndra server* — so everyone else
knows the paragraph is not.

The register differs by audience. The **facts** never do, and neither does
the vocabulary: one word per thing, for everybody.

## 2. Register

Syndra belongs to a college. Its voice is the voice of a well-run university
office: courteous, unhurried, exact. It respects the reader's time and their
intelligence, and it never performs either.

- **Calm.** No exclamation marks. No urgency the situation does not have. A
  queue of forty is "forty changes waiting", not "40 changes need your
  attention now!"
- **Courteous, not servile.** No "please", no "sorry", no "oops". Courtesy is
  shown by being clear, by saying what will happen before it happens, and by
  never blaming the reader for what the software did.
- **Exact.** A number has a unit and a referent. A time says when. A
  consequence names the person it falls on. "Some of these may not apply" is
  not a sentence Syndra writes; "3 of the 12 already hold this role and will
  not change" is.
- **Plain, but not simplified.** Short words where a short word is as exact —
  never a longer paraphrase in place of the right term. "The changes this edit
  set off" is not plainer than "cascade", it is vaguer and four words longer,
  and it leaves the reader without the word the rest of the product uses.
  Precision is the courtesy; §6 says where a term carries its definition with
  it. The reader should never feel a sentence was written to sound
  authoritative, nor that it doubted them.
- **Never clever.** No wordplay, no arch asides, no jokes. Cleverness costs the
  reader a second reading and gives them nothing for it.
- **Never lecturing.** Design rationale belongs in code comments and in this
  document, not on screen. A sentence that begins "This section keeps its
  seat so that…" is talking to the developer.
- **Second person, present tense.** "You can revoke this" rather than "The
  operator may revoke this". "Syndra sends the change" rather than "the change
  will be dispatched".
- **Whole sentences.** A label may be a noun phrase. Anything longer is a
  sentence with a full stop, and reads as one.

### The keeper's voice

Syndra speaks as the door-keeper who knows everyone (A-18, owner-accepted 5 Nov 2026):

- She uses your name and knows the time of day.
- She speaks up only when something has changed for you.
- When everything is in order, she says so in one short sentence and stops.
- She uses the door and the list only where they are literally true. Drift really is "someone inside who isn't on the list". She never uses them to decorate.
- She doesn't joke, doesn't exclaim, and never speaks in a confirm, an error that needs action, or a log.

The character is in *when* she speaks and *how exactly*, not in extra words. Strings added by A-18:

| Where | Words |
|---|---|
| My access, calm | "Nothing needs you right now." (the same words as Home) |
| My access, greeting | "Morning, Cody. Here's what you can use." (Morning before 12, Afternoon before 17, Evening after, and Evening through the quiet hours, 22:00 to 05:00, so nobody is told Morning at 2 a.m.; the hours are the makerspace's configured zone, never the browser's: `dayPhase`, the same part of the day as Home's light, A-24 §3.1) |
| My access, quiet month | "Nothing has changed in the last 30 days." |
| My access, access starts | "From today, you can use Laser cutting." |
| My access, Zitadel has no account with the member's sign-in (the read's 404, 7w-6) | The greeting stays, then the line: "Zitadel has no account for you, so there's no access to show." and under it "Ask makerspace staff to check your account." Never "That item no longer exists", and never "Couldn't load your access": nothing failed. |
| Drift, all clear | "Everyone inside is on the list, and everyone on the list is inside." |
| Unfinished revocations, all clear | "Everyone whose access was revoked is out." |
| Home's date line, a term's first or last day | "Last day of Monsoon term", "First day of Spring term" |
| Account sheet, About Syndra | the story of the name, closed until opened |

## 3. Shape of a sentence

1. **Consequence before mechanism.** Say what happens to the person first;
   say how Syndra does it only if the reader needs it to decide.
   *Not:* "The row is enqueued to the outbox and dispatched on the next drain."
   *But:* "Their access ends within about a minute."
2. **Name who acts.** "Syndra creates the account." "You decide." "TrueNAS
   refused it." Passive voice hides the actor, and the actor is usually the
   thing the reader most wants to know.
3. **One idea per sentence.** Two consequences are two sentences.
4. **No stacked negatives.** "Cannot be undone" is one negative and fine.
   "Not unless nobody has not…" is not written.
5. **Every pronoun has a visible referent.** "It" and "this" refer to a noun
   in the same sentence or the one before. When in doubt, repeat the noun.
6. **Say what did *not* happen.** Every refusal and failure ends with the
   state of the world: "Nothing was changed." Every partial outcome says
   which part. The reader must never have to guess whether to try again.
7. **Say what to do next**, when there is something to do — and say where.
   "Ask makerspace staff" is a next step. "Contact an administrator" is not.
8. **Numbers carry their unit and their whole.** "3 of 12 people", "2.4 GiB",
   "in 14 days", never a bare "3".
9. **Times are absolute and relative together** where the gap matters:
   "12 Sep (in 14 days)". A relative time alone rots; an absolute one alone
   makes the reader do arithmetic.
10. **A system is named by its name.** TrueNAS, Zitadel, Google. Never "the
    target", "the provider", "upstream". If the name is not known, say "the
    connected system".

## 4. What every page carries

Every page has a **title** and a **lede** — one or two sentences under the
title that answer, in this order:

1. what this page shows,
2. when you would come here,
3. for a queue or review list: what happens if you do nothing.

The third is the sentence most often missing and most often needed. Ignoring
*Expiring access* ends someone's access; ignoring *Holds due* keeps it
blocked; ignoring *Pending changes* means nothing is sent. Each of those pages
says so in its lede, in the same breath as what the page is.

The lede lives in `PageHeader`'s `lede` prop. `meta` is for metadata — a
count, an email, an identifier — and never for a sentence. A page with no lede
fails the guard, unless its first content already answers the lede's
questions better, argued in the guard's `LEDELESS` list. One page is there: an
app's page, whose summary says what the app gets (A-15 §1, owner, 3 Nov).

Every **section** has a heading of five words or fewer that names the thing
listed, not the mechanism that produced it. "Not created by Syndra", not
"Unvouched bindings".

Every **empty state** says what would put something here. "No requests
waiting. Requests appear here when a member asks for access." Never "Nothing
here" alone.

Every **term this document lists as glossed** is glossed on its first
appearance on the page, in a parenthesis or a short following clause, in the
words section 6 gives. Once per page, not once per product: a member who
opens *Network storage* has not read *Bundles*.

## 5. What every action carries

**The button names its object.** "Revoke this role", "Send 12 changes",
"Approve for Cody". Never "OK", "Go", "Submit", "Confirm" alone. Out of
context — read by a screen reader from a list of buttons — the label must
still say what it does.

**The consequence comes before the click.** A line above or beside every
button that changes something, stating what will be true afterwards and for
whom. Destructive actions get a short titled list, *What happens*, with one
bullet per consequence and the alternative named beneath it.

**Confirmation follows the three rungs** (`one-control-surface`), and the copy
of each rung is fixed:

- *Rung 1* — the button carries the number: "Apply to 12 people"; a plan
  that cancels waiting changes carries that too, in the cancel step's shape:
  "Cancel 2 and apply to 12 people" (A-21 §2.5).
- *Rung 2* — a sentence to tick, with the number inside it:
  "I understand this revokes access for 12 people."
- *Rung 3* — type the name. The label says what unlocks: "Type **Laser
  Cutter** to confirm. The button below unlocks when it matches."

**A preview is called a preview.** Every dialog that previews before applying
opens with the same sentence: *"Syndra first shows exactly what would change,
person by person. Nothing changes until you press Apply."*

**The outcome is a sentence, not a status.** What happened, to how many, and
what did not. "Applied to 9 people. 3 already held this role and were left as
they were." A failure ends with "Nothing was changed." A partial outcome names
both halves.

**A queued outcome says where it went and what moves it.** "Recorded in
Syndra and waiting to be sent to Zitadel. Nothing has changed there yet; send
it from *Pending changes*."

**A change the system didn't take says when it goes again** (owner, 5 Nov
2026). One retry model, one sentence, wherever it was sent and on its row:
"Zitadel didn't answer. Syndra sends it again at 14:05 (try 2 of 6)." The time
is in the makerspace's zone. It is queued, never "Sent", and carries no "send
it" link: Syndra sends it on its own, unless the role waits for you. When the
tries run out, or the system refuses a try: "Syndra stopped sending it", listed on Pending changes under *Syndra stopped sending*. A member's own password says
"Not confirmed yet. Syndra is trying again at 14:05. Keep this page open." The
words live in `ui/src/lib/retry.ts` and nowhere else.

**An outcome always says the next step, or that there is none** (owner, 5 Nov
2026: "along with clear communication, there should be clear next steps or
lack thereof"). Every outcome, state and notice ends on one of two things: what
to do and where, as a link or button when there is one ("Press Send on Pending
changes", "Check TrueNAS under System", "Ask Cody to sign in once"), or an
explicit *Nothing for you to do.* ("Nothing for you to do. Syndra sends it
again at 14:05 and says on Home if it stops sending it."). Silence is never the "none",
with one exception, for table rows only (below).
It holds by construction: `nextStepOf` (`lib/outcome.ts`) gives every outcome
kind its step and `ActionOutcome` draws it in every placement; `retryNextStep`
(`lib/retry.ts`) gives every retry state its step and `RetryStatus` draws it;
`ErrorState` ends on `nextStep`. A caller who knows better sets `next`. Guard:
`lib/__tests__/next-step.test.tsx` fails on any kind or state with no step.

**A healthy table row is silent** (owner, 18 Nov 2026, D-1 Q5; G17): in a table,
a healthy row (usable, and waiting on nobody) whose step would be "Nothing for you to do."
says only its state ("Ready to use"), and a step is written only where there is
one. `rowStep` (`lib/account-standing.ts`) is the one place that decides it,
for the account tables on a system's page. The exception is that narrow and no
wider: a row that is not healthy still ends on its step, or on "Nothing for you
to do." when that is its step ("Not usable yet", "Waiting on TrueNAS"), and every
outcome, notice, empty state and card (a member's own account card among them)
still ends on one. The same guard fails on any row that is not healthy and has
no step, and on a healthy row that drops a step of its own.

| State | Word | Next step, or none |
|---|---|---|
| Sent, confirmed | Done / the act's word | Nothing for you to do. |
| Waits for you (a role marked to wait) | Waiting for you to send → | Press Send on Pending changes (the link). |
| Retrying | Zitadel didn't answer. Syndra sends it again at 14:05 (try 2 of 6). | Nothing for you to do. Syndra sends it again at 14:05 and says on Home if it stops sending it. |
| Not taken, and this server sends nothing again on its own (`REVOCATION_DRAIN_ENABLED=false`) | Zitadel didn't answer after one try, so Syndra won't send it again on its own. | Press Send on Pending changes to try again. |
| Stopped sending (out of tries, or refused) | Syndra stopped sending it. | Give a role again from the person's page; a revocation shows in Drift after the next check, to revoke there. Then Mark seen on Home. |
| Sends itself (a revocation) | On its way | Nothing for you to do. Syndra sends it on its own and says on Home if it stops sending it. |
| A role's standing, per person (`lib/standing.ts`, one-path W3b; the backend works it out, screens only render it) | Operator: held In Zitadel; sent Sent, not seen back yet; waiting Not sent to Zitadel yet (with Given … ago and Waiting for you to send); removing Being removed; not held Not in Zitadel; not known Couldn't check Zitadel. Member: held silence; sent and waiting On its way; removing Being removed; not held Not there yet; not known Couldn't check. | Waiting: Press Send on Pending changes (operator). Sent and removing: nothing for you to do. Not held: Decide on Drift. |
| May have gone through | Some of this may have gone through. | Check *where* before trying again. |
| Failed | Failed | Try again in a minute. If it keeps failing, ask the person who runs the Syndra server. |
| Refused | Refused | What refused it says the step: sign in again, ask someone with access, reload, or change what it names. |
| A member's own password, retrying | Not confirmed yet. Syndra is trying again at 14:05. | Keep this page open. It says here when it's done. |

**Retries are seen in both views.** While Syndra is sending changes again on its
own, Home says so in *Sent again on its own* and the rail carries a pill beside
Home (and beside Pending changes in Advanced): amber "↻ 2" while retrying, danger
"! 1" once it gave up. A change Syndra stopped sending stays until you press **Mark seen**; it is yours alone, so each person marks their own (migration 000082).

**Every Notice ends on a next step or none** (6 Nov): `Notice` takes `next` (what to do, or where to go) or `nothingToDo` (why there is nothing; drawn as "Nothing for you to do." plus it). One is required by its types.
Retrying changes are never counted as "waiting for you to send".

**While Zitadel isn't answering, the line before the act is exact per act**
(`useWaitsBeforeLine(op)`): "Zitadel isn't answering. Syndra records the access
now and sends it on its own once Zitadel answers, so there is nothing for you
to send. A role marked to wait still waits for you to send it." (the removal,
the change). Never "will wait for you to send": a removal goes on its own, and a
role given while Zitadel is down is retried on its own.

**The action signing key's states** (`app/zitadel/page.tsx` `keyState`,
`SigningKeyGuide.tsx`):

| Word | Means | Next step |
|---|---|---|
| Within its limit | Replaced in time | Nothing for you to do. Syndra replaces it on its own before it is due. |
| Replacing | Zitadel is making a new key | Nothing for you to do. |
| Not confirmed | Replaced, the test sign-in didn't confirm it | Claims delivery says what the test sign-in got. |
| Partly replaced | Zitadel replaced one key but not the other; the old one still works for the other | Replace now again to finish, or do it by hand. |
| Not known | Zitadel didn't answer and the read-back failed, so nobody can tell; the old key keeps working | Check the row in a minute. If it still says Not known, press Replace now. |
| Not replaced | Zitadel refused; the old key still works | Syndra tries again on its own at the named time, or Replace now. |
| Past its limit | Overdue | Replace now, or Syndra does it in the next quiet hours. |

**Background timing is said as it is.** The revocation and retry runner ticks
every minute, so a revocation "sends on its own, within a minute"; Zitadel's
setup is checked "when Syndra starts and every 10 minutes after". Never "every
few minutes" for either.

**The first 100ms is said in the future tense.** While a write is in flight the
seat says what Syndra *will* do, never that it did (A-19 P2). The forecast is a
sentence about Syndra's own next step, never a claim about the target, and it
carries no number. When the server answers it crosses to the true word. The
words are `FORECAST` in `lib/outcome.ts`; a test holds this table to it.

| Act | While it is in flight | When it has happened |
|---|---|---|
| Approve | Will be approved | Approved |
| Decline | Will be declined | Declined |
| Extend | Will be extended | Extended |
| Remove (a bundle out of a person's set) | Will be removed | Removed |
| Revoke direct access | Will be revoked | Revoked (A-22 Q4) |
| Revoke under Drift | Will be revoked | Taken: Removed in Zitadel. Not taken yet: the retry line ("Zitadel didn't answer. Syndra sends it again at 14:05 (try 2 of 6)."). Halted with the drain on: On its way, Revocations send on their own. Drain off: Recorded in Syndra. The revocation waits in Pending changes until someone presses Send. Drain not read yet: Not in Zitadel yet, then "Open Pending changes to see what has not reached Zitadel yet." A role that waits: Waits for you, Waiting for you to send. Refused: Refused by Zitadel. Applied: Revoked |
| Apply bundle changes (Manage bundles) | Will be applied | Recorded; failure Not applied |
| Keep | Will be kept | Kept |
| Lift a hold | Will be lifted | Lifted |
| Give | Will be given | Given |
| Cancel a queued change | Will be cancelled | Cancelled |
| Adopt | Will be adopted | Adopted |
| Mark as owned elsewhere | Will be marked | Marked |
| Replace the action signing key | Will be replaced | Replaced |
| Anything Syndra knows will wait | Will wait for you to send | Waiting for you to send |

**Anything Zitadel refused outright** has no forecast of its own (the act's own forecast stands) and, once it happened, reads Refused by Zitadel: "{Done} in Syndra. Zitadel refused this: {cause}." Then "It isn't in Zitadel, and Syndra won't send it again. Pending changes lists it under Syndra stopped sending." The step: give or extend it again from their page once the reason is fixed; a revocation shows in Drift after the next check, to revoke there. Never "Nothing was changed.": Syndra recorded it.

**A refusal's cause is said in plain words** (`refused:<cause>`, `lib/wait-reason.ts refusalCause`; a plan row's seat under "Zitadel refused" is `lib/plan-groups.ts refusedSeat`, "Zitadel refused this: {cause}. {step}", under the row's own plan words): not allowed, "Syndra's service account isn't allowed to make this change" (and the step starts "Ask whoever runs Zitadel to let Syndra's service account change grants."); not found, "it no longer has this person, project or role"; not valid, "it said the change isn't valid"; anything else, "it gave a reason Syndra can't put in plain words".

**A single act that would cancel a waiting change says so before the press**
(A-21 §3, architecture deepening 1.2). The sheet reads the act's plan as soon
as it has enough to plan, and its before-line says it: "Giving it cancels the
removal Randy Orton queued 2h ago. Nothing is cancelled until you choose on the
next step." became, with the owner's 8 Nov rule that give is only a verb,
"Giving it cancels removing Member in Laser Lab from Randy, which was waiting for
you to send." (several: "Giving it cancels 2 changes that are waiting.");
"Revoking it cancels giving Member in Laser Lab to Randy, which was waiting for
you to send.", "Approving cancels removing … from …, which was waiting for you to
send." (in the
row's "If you approve:" line), "Applying cancels …" (Manage bundles),
"Adopting it cancels …" (Drift's Adopt), "Revoking it cancels …" (Drift's
Revoke), and on Zitadel › Users, where each role is its own planned act and
the line is every role's plans together: "Revoking it cancels …" / "Revoking
them cancels …", "Giving them cancels …", "Replacing them cancels …" (task
1.9). A Zitadel › Users write whose plans moved writes nothing: "Nothing was
changed. Their access moved while this was open." with "Read the lines above
again, then press Give roles in Zitadel again." (the button's own words). A
revoke there of a role Syndra still gives is kept: "Keeps Member in Laser
Lab, because a bundle, a direct grant or an automatic rule still gives it."
Extend on a row (Expiring access,
Home, a person's page) reads its plan at the press, so it pushes the step
then ("Cancel it and extend"). The press
pushes the cancel step at once; an act that cancels nothing gains no step.
While the plan is read the act is held: "Checking what giving it does." /
"Checking what approving does."; unread: "Held until Syndra can read what
approving does." and "Syndra couldn't read what approving does, so it can't
show what else this would give or cancel. Try again to read it." What the
automatic rules add is the planner's sentence, one source: "Also gives
Trained in Laser Lab, by the automatic rule from Member in Laser Lab."

**What set a change off, and why** (architecture deepening 1.6a, 1.8a). A
rule's queued change names the role one step before it in a chain, as it was
when the change was queued, so editing the rule later renames nothing: "Rule
from Trained in Laser Lab" on Pending changes, "by the automatic rule from
Trained in Laser Lab" in Change history (on a rule's write inside a bundle's
change, or one step further down than the rule edited). A rule since retired,
or unknown: "Automatic rule" on Pending changes, "by an automatic rule" in
Change history. The operator's reason is quoted, “term start”, once on each
line that shows the change: under the event on the Audit page, a person's
Activity and Home (a bundle given or taken, a role given, extended or
removed, a sign-in lookup), and under each Zitadel row on Pending changes.
Nothing when none was given, and Syndra's own words are never quoted as a
reason: the reason column also holds Syndra's labels ("Mapping rule
cascade", "Extended from Home", "Direct access removal" …), so a surface
quotes only the backend's `said` (`db.Said`, one list, guarded in
`repoguard/said_labels_test.go`), never `reason`. A new fixed reason
goes on that list in the same change. Where
it goes is said truly: the bulk dialog's "Syndra keeps it with each person's
change." and the sign-in lookup's "It's on the Audit page with your reason."
(it said Change history, which holds bundle and rule changes only).

**A revoke that only cancels is the cancel, said plainly** (owner, 8 Nov: "give" is only a verb, so the sheet says what was going to happen, to whom, and that it has not). Lede: "Given to
Liv on 3 Nov by Randy Orton, and still waiting for you to send." Title: "Cancel giving Member in
Laser Lab to Liv?" (never "Revoke direct access to …", which is not the act). Body: "It's still waiting for you to send, so Liv never had it. Nothing is sent to Zitadel."
Button: "Cancel giving it" ("Cancel giving the Safety bundle to Liv?" for a bundle, same buttons;
"Cancel removing Member in Laser Lab from Randy?" and "Cancel removing it" for a waiting removal); the
dismiss beside it is "Keep it waiting", never a second "Cancel". Once pressed, the sheet
is its result (A-22 G22): the lede, body and before-line leave with the form. Result: **Cancelled**, "Member in
Laser Lab won't be given to Liv. It never reached Zitadel." / "Member in Laser Lab stays with Randy. The removal never reached Zitadel.", then "Nothing for you
to do."

**A plan is grouped by how each change travels** (A-21 §Q1, architecture
deepening 1.7, `lib/plan-groups.ts`). People, not writes; one row per person;
the heading says which, the row says what, in the planner's words, before and
after Apply. Folds, in this order, and a fold with nobody in it is not drawn:

| Before Apply | After Apply | Dot | Faint line under it |
|---|---|---|---|
| Straight away | Done | none; after, healthy, blooms once when every written row reached | none |
| Will wait for you to send | Waiting for you to send → (the link) | amber | "Because Trained in Laser Lab always waits for you." / "Because A and B always wait for you." |
| (after only) | Zitadel didn't answer | amber, still | the retry line ("Zitadel didn't answer. Syndra sends them again at 14:05 (try 2 of 6).") |
| (after only) | Zitadel refused | danger, still | none; each row: "Zitadel refused this: {cause}. {step}" |
| Left as they are | Left as they were | none | none; each row keeps its Badge, No change or Refused |

Counts: "1 person" / "4 people" (the dialog's own noun). The footer's
before-line: "Every change goes to Zitadel when you apply." · "Every change
waits for you to send. Nothing reaches Zitadel until you press Send on Pending
changes." · "Apply sends 6 changes to Zitadel now. 3 wait for you to send."
The before-line and the result clauses count changes (each row's roles that
go and wait), never people: a person under the wait fold for one role still
has the rest sent straight away (browser pass, 8 Nov; it said "7 people's
changes"). The fold headings and the result word still count people. · then, with a row that only cancels, "For 1, this only
cancels a change that's waiting; nothing is sent." / "For 2, this only cancels
changes that are waiting; nothing is sent." · nothing to apply: "Nothing here
would change, so there is nothing to apply." (said once, as the disabled
button's reason). The result: the word ("Given to 11 people", "Given to 9 of
11 people", "Revoked from …", "Extended for …"), then one clause per fold in
fold order, in changes: "All 11 are in Zitadel now." / "6 are in Zitadel now." · "3 wait
for you to send." / "All 11 wait for you to send. Nothing has reached Zitadel
yet." · "1 isn't in Zitadel yet; Syndra sends it again on its own." / "2
aren't in Zitadel yet; Syndra sends them again on its own." · "Zitadel refused
1; the row says why." / "Zitadel refused 2; each row says why."; then one
step: the Send link, "Follow the step on each row Zitadel refused, below.",
the retry's "Nothing for you to do. Syndra sends them again at 14:05 …", or
"Nothing for you to do." Retired: the "Will change" badge on a grouped plan
(flat plans keep it), "No change for N · N refused. Syndra leaves those as they
are.", "Every selected person will change.", "N more changes from automatic
rules wait in Pending changes for you to send." (a rule's role counts in the
person's fold), and the sentences that overwrote a row after Apply ("Recorded
in Syndra. A role it gives always waits for you, …").

**When a person's access moved while the sheet was open, nothing is written**
(A-21 §3.3). In a sheet, one Notice: "Nothing was changed. Liv's access
moved while this was open." with "Read the note under the form, then press
Give role again." (the button's own label), and the note is the fresh plan. In
a row (Approve): "Nothing was changed. Liv's access moved while you looked."
then "Read the line above, then approve again." Extend on a row: "Nothing was
changed. Liv's access moved while you looked." then "Press Extend again to
read it afresh." Drift's Adopt sheet: "Nothing was changed. Liv's access
moved while this was open." with "Read the lines under the role, then press
Adopt in Syndra again." Never "stale" or "plan".

**Extending sends nothing to Zitadel** (architecture deepening 1.2a): Zitadel
has no end dates, so an extension is never "queued", never "waits for you" and
never "once sent". The result is **Extended**, "Extended by 90 days", then the
plan's own sentence ("Keeps Member in Laser Lab until 3 Dec 2026.") and the
row's closing line; then "Nothing for you to do.". A plan that refuses says
the planner's words ("Already ends later than this would make it. Nothing was
changed.") and its step.

**Adopting says the planner's sentences** (1.3): what it records ("Records a
direct grant, so the access stops being unexplained and starts being owned.
Nothing is sent to Zitadel for it."), then each "Also gives …" and "Giving …
waits for you to send.". What the rules give is sent straight away, so the
result says "1 more change from automatic rules waits in Pending changes for
you to send." only when some of it waits.

**Manage bundles says whether it finishes now or waits**, from the plans:
"This goes to Zitadel when you apply." / "This waits for you to send." /
"Apply sends 2 changes to Zitadel now. 1 waits for you to send." / "For 1,
this only cancels a change that's waiting; nothing is sent." Every staged
change's cancels are one step: "Cancel all 3 and apply 2 changes".

**Extending says nothing goes to Zitadel, because nothing does** (architecture
deepening 1.2a; settled 5 Nov: Zitadel has no end dates, Syndra ends access on
the day). The plan: "Keeps Member in Laser Lab until 3 Dec 2026." then
"Nothing is sent to Zitadel, which has no end dates. Syndra ends the access on
the day." An extension never waits for you and is never "queued"; its forecast
is the act's own ("Will be extended"). It asks before it cancels a removal
still waiting: the press reads the plan and pushes the step ("Cancel it and
extend"). Refused: "Already ends later than this would make it.", "Has
no direct grant with an end to extend." or, ticked rows that have gone, "None
of the selected grants are theirs any more." with "Read the list again to see
what they have now."

**Every bulk row is the planner's sentence** (architecture deepening 1.3),
the same words the single act says: a give "Gains Member in Laser Lab." then
"Expires 3 Dec 2026." / "No expiry."; a removal "Loses …" or, with no direct
grant, "Holds no direct grant here." with "Keeps the role another way, through
a bundle or an automatic rule. Remove that instead."; an approval the single
approval's words, a refusal ending "Decline it to close the request."; an
adoption "Adopted into Syndra (Member in Laser Lab)." then "Records a direct
grant, so the access stops being unexplained and starts being owned. Nothing
is sent to Zitadel for it."; a publish or move "Moves from v2 to v3." then
"Gains …" / "Loses …", "Stays on v2.", "Already on v3.", or "Everything in
this version they already hold another way, so nothing is sent to Zitadel."
What the rules add, what waits ("Giving Trained in Laser Lab waits for you to
send.") and what it cancels follow, in that order. Role names, never keys; no
arrows.

**The drain switch is said only once it is read.** Until the indicators answer (or when they can't), nothing says "on its own" or "until you press Send": the sentence says what is known and ends on "Open Pending changes to see what has not reached {system} yet.", where {system} is Zitadel or the connected system the change is for. The rail pill says "Syndra stopped sending N changes", the same words as Home and Pending changes.

## 6. Vocabulary

One word for one thing, everywhere, and the precise word in preference to a
paraphrase of it. Where the precise word is a term of art, it carries its
definition with it rather than being replaced by a plainer, vaguer one.

### The mechanism

`lib/glossary.ts` holds every defined term, once. `<Term name="cascade">` sets
the word in the sentence and puts the definition one hover, tap or Tab away.

Mark up a term's **first appearance on each page**, and only the first. A page
that marks up every occurrence is a page of dotted underlines; a page that
marks up none has left a reader with nowhere to go. A member who opens
*Network storage* has not read *Bundles*, so "first use" is per page, not per
product.

Three kinds live in the glossary, and the difference decides how the copy
around them reads:

- **Products** — Zitadel, TrueNAS, Google Workspace. Use the bare name. Never
  gloss inline: no "Zitadel (the service everyone signs in through)". Marked
  up on first use so a new colleague in their first week has somewhere to look.
- **Standard terms** — grant, entitlement, provision, reconciliation, drift,
  claim, token, OIDC, SAML, role key, service account. The field's own
  vocabulary. Use it plainly. The definition is a courtesy, not a lesson.
- **Syndra's own** — bundle, automatic rule, cascade, outbox, drain, hold,
  mapping, merge finding, adopt, baseline, log anchor, unvouched, intent
  ledger. Nobody knows these from experience, however senior. Their
  definitions carry the consequence, not just the meaning, because they are
  the only explanation the product ever offers.

Adding a term to the glossary is how a word becomes permitted. A term of art
that is *not* in the glossary is not licensed by this section — it is
unexplained jargon, and the fix is to define it, not to paraphrase it away.

### One name per thing

These are not difficulty problems, they are consistency problems: the same
thing under two names reads as two things.

| Say | Not |
|---|---|
| **Zitadel** | the identity provider (as a name), the provider, the directory, the catalogue, upstream, downstream, IdP |
| **TrueNAS**, or the system's own name via `targetLabel` | the target, the NAS |
| **connected system** (the class) | target, integration |
| **person / people** | user, subject, principal, holder (as a noun) |
| **makerspace staff** — in member-facing copy | lab manager, steward, operator, whoever runs the makerspace |
| **revoke** — end a person's access | withdraw access, take away, drop, retire access |
| **withdraw** — a member takes back their own request | — |
| **cancel** — undo a change still waiting for you to send ("Cancel giving it", "Cancel removing it", the row verb "Cancel"; the dismiss is "Keep it waiting"; result **Cancelled**). A waiting change is named by what it was going to do ("giving Member in Laser Lab to Randy", "removing it from Randy"), never "the waiting give" | withdraw the queued grant, withdraw the queued change, withdraw (of a queued change) (A-21 §3.2, 8 Nov) |
| **remove** — take a thing out of a set | — |
| **delete** — an object ceases to exist | purge |
| **retire** — a bundle closes to new members | delete (of a bundle) |
| **preview** then **apply** | rehearse, dry run, simulate |
| **send** — dispatch what is waiting | flush |
| **decline** | deny, reject |
| **lift** — end a hold | release, unblock |
| **give** — a role, a bundle (result: **Given**; audit: "Gave a role"). **A verb only (owner, 8 Nov 2026):** never "the give", "a waiting give", "give-up", "gives of"; where a sentence needs a noun it names what is waiting, the role and the person, or says "stopped sending". Guarded by `plain-language.test.ts`. | grant direct access, grant access, granted (owner, A-17 Q7, 5 Nov). "Direct access" stays only as the noun for what *revoke* ends; the stored `direct_grant.*` codes and "Grant id" in lineage are technical and unchanged |

*Operator* names an audience and a view. It is correct on staff screens and
wrong in anything a member reads.

### States

One set of words for a change's life, everywhere it is reported:

**waiting to be sent** → **sent** → (**failed**, and Syndra will retry) →
(**given up**, and a person must act). Plus **no change** (already in that
state) and **refused** (Syndra declined, and says why).

### Pages

| Nav label | What its lede says it is |
|---|---|
| **Home** | what needs you today |
| **People** | everyone Syndra knows, and what each can use |
| **Projects / Roles / Apps** | what access is made of |
| **Requests** | what members have asked for |
| **Bundles** | sets of roles handed out together |
| **Automatic rules** | roles that follow from other roles |
| **Pending changes** | changes waiting for you to send |
| **Change history** | what each edit set off, and whether it landed |
| **Access map** | how roles, bundles and rules connect |
| **Drift** | access with no record explaining it |
| **Unfinished revocations** | access somebody revoked that is still there |
| **Expiring access** | access that ends soon, whether or not you look |
| **Holds due** | holds past their review date, still in force |
| **Audit** | what people did in Syndra |
| **Zitadel** | whether Syndra can reach it, and what it holds |
| **Connected systems** | the systems Syndra maintains accounts on |
| **Incoming events** | what reached Syndra from outside |

A page's title names **everything** the page shows, never one of its parts.
If a filter offers a source the title does not admit, the title is wrong —
that is how *Incoming events* spent a release called *Zitadel events* while
carrying onboarding triggers Zitadel never sent.

### An app's claims page (A-15, A-16)

| Say | For |
|---|---|
| **The roles each person holds in {project}, as a list** | the roles claim's line ("as text" when sent as text) |
| **All 7 roles, in Syndra's words.** · **Both roles, …** · **Its one role, …** · **All 7 roles, in NetBird's words.** · **6 of 7 roles. Staff as `netbird-staff`; Guests left out.** · **5 of 7 roles. 2 renamed, 1 left out.** | the roles line's faint state (`rolesState`) |
| **New in this draft.** | a line the saved shape lacks |
| **No roles. {app} gets none from Syndra.** | the first line when nothing carries roles |
| **Zitadel sends `email`** · **Sent as `groups`** · **Then choose the roles** · **Then name it and set it** | the add menu's right seat: why an entry is muted, or the one choice still to make (`ADD_MENU`) |
| **Add a claim inside** · **Nothing: top level** · **A new object** | an object's editor, and the Inside field |
| **Name it and give it a value.** · **Give it a value.** | a fixed value that isn't finished |
| ~~Claim rows~~ | gone with its fold (A-16) |
| **Show the checks** / **Hide the checks** | the preview's trail, one step away while everything passes |
| **All five checks pass** · **Check 1 fails** · **Checks 1 and 5 fail** · **Check 4 needs a look** | the verdict line, each with " on this draft" when a draft is previewed (`verdictOf`) |

### Still never on screen

Not jargon — noise, or the developer talking:

`payload`, `mutation`, `idempotent`, `fixture`, `seeder`, `hydrate`,
`truncated` (say *cut short*), `degraded` (say what could not be read),
`manifest`, `node`, `edge`, `hop`, and any raw identifier where a name
resolves. No `please`, no `sorry`, no `oops`, no exclamation marks.

Design rationale never appears on screen. A sentence explaining why a section
keeps its seat is written for whoever maintains the code, and belongs in the
code.

## 7. Members and staff read differently

Same facts, same vocabulary, different register. A member is not an
administrator, so their copy names a person to ask rather than a mechanism to
understand — but it does not hide which system they are dealing with. A
student whose share will not mount searches for *TrueNAS*, not for "the
network storage server".

| Fact | To staff | To a member |
|---|---|---|
| a role held via a bundle | "Via Lab Tech (bundle)" | "Because you're in Lab Tech" |
| access expiring | "Ends 12 Sep" | "Ends 12 Sep. Ask before then if you still need it." |
| a hold | "On hold until 3 Oct: safety refresher" | "Paused. Makerspace staff will look again on 3 Oct. If you think this is a mistake, ask them and mention the reason shown here." |
| a queued change | "Waiting for you to send →" | "On its way. Given 15 Oct. It starts working once makerspace staff send it." |
| the sign-in service | "Zitadel" | "Zitadel", marked up so the definition is one tap away |

Members never meet *operator*, *drift*, *cascade*, *outbox* or *reconcile*:
those name work they do not do. They do meet the products they use, by name.

## 8. Errors and system failures

- Say which thing failed and which did not: "TrueNAS did not answer. Syndra
  itself is fine, and nothing was changed."
- Say the state of the world: "Nothing was changed." "Your request was
  saved; the confirmation did not send."
- Say the next step, and where: "Try again in a minute. If it keeps failing,
  ask the person who runs the Syndra server and quote the reference below."
- The reference is called a **reference**, is shown in full, and carries the
  line "Quote this if you ask for help."
- Never show a stack, a code path, an HTTP status, or a raw identifier as the
  message. Those may sit under a "Technical detail" disclosure for the person
  who runs the server.

**A part that couldn't be shown** (addon-contract, "each system fails alone").
When one system's part of a page throws while drawing, `SystemBoundary` says so
in that part's place and the rest of the page stays. The sentences live in
`components/results/copy.ts`; `resultsCopyGuide.test.ts` fails when this table
and that file disagree. `{name}` is the system's name as the page calls it.

| When | Says |
|---|---|
| One system's card, on a member's page or a person's page | Couldn't show {name}. |
| One region of a system's own page (its heading names the part) | Couldn't show this part. |
| Below either | Nothing was changed. |
| The next step, to a member | Press Try again. If it keeps happening, ask makerspace staff. |
| The next step, to staff | Press Try again. If it keeps failing, ask whoever runs the Syndra server. |

## 9. Accessibility copy

- A button's visible text is its accessible name. `aria-label` is used only
  for an icon-only control, and then says the whole action: "Copy your
  account name", not "Copy".
- Colour never carries a meaning alone. Every dot, tint and badge has a word
  beside it or a visually-hidden one inside it.
- Status regions (`role="status"`, `role="alert"`) always contain a sentence.
- A field's label is its name; its hint is a separate element (`FieldHint`),
  never inside the label. Errors are associated with the field they concern
  and say what to change.
- Links say where they go: "Open Pending changes", never "here" or "→" alone.
- Counts in links say what they count: "12 people", never "12 →".
- Placeholders never carry instructions. Instructions go in the hint.

## 10. What the guard checks

`plain-language.test.ts` reads every component's copy — JSX text and string
literals, through a tokenizer that knows where code and comments are, and that
reads a capitalised one-word literal as a label — and fails on:

1. a name from the *one name per thing* table's right-hand column;
2. a word from *still never on screen*;
3. a `PageHeader` with no `lede`;
4. a sentence in `meta`;
5. an exclamation mark, or `please` / `sorry` / `oops`;
6. a bare `Dismiss`, `OK`, `Submit`, `Confirm`, `Go` as a whole button label;
7. an `aria-label` that is a single verb;
8. a glossary term used on a page that never marks up any term — the
   definition is reachable from somewhere on that page, or the term is
   unexplained jargon again;
9. an `ARGUED` entry whose file no longer exists.

Exceptions are argued in `ARGUED`, one reason each, and that map is the record
of every place the product chose to break its own rule.

What it cannot check is whether a sentence is **true**. Every word in "Zitadel
events" was permitted vocabulary; the claim was false. A title that names part
of its page, a timing that does not match the scheduler, a sentence true in
one branch and false in another — those are found by reading the copy against
the code that produces it, and nothing here substitutes for that.

## 11. Messages in their place (A-22, owner 8 Nov 2026: yes to Q1 to Q7)

Rules G20 to G31 (`design_handoff_syndra/reconcile-2026-10/RULES.md`, "Messages (A-22)"); the sweep is `from-design/A-22-every-message-in-its-place.md`.

- **Title, dismiss, act.** The title is the act in the button's words, a question mark only when the act takes something away (Q2); the act names its verb and object; the dismiss says what it keeps: **Keep it**, **Keep them**, **Keep them open**, **Keep it waiting** (a cancel of a waiting change), **Keep tracking it**, for acts that take away, retire, cancel or decline; **Cancel** only on forms that create, ask, give or record; **Back** a step behind; **Close** after a result (Q1). Two buttons in a pair never share a verb.
- **After a result the sheet is its result** (Q3): the lede, the What-happens list, the tick and the before-line leave with the form; the header keeps chip and title; the footer is one outline Close. A failed press keeps the form so it can be pressed again.
- **One result slot per surface**, cleared by the press before it writes (G23).
- **Words.** Revoke direct access and Drift: forecast **Will be revoked**, **Revoked**, **Not revoked**; **Removed** stays for a bundle out of a person's set (Q4). Manage bundles: **Will be applied**, **Recorded**, **Not applied**. Every failure is "Not" plus the act's word; "Refused by Zitadel" when Syndra recorded it and Zitadel refused. Retired for good (the guard fails on them): Didn't go through, Couldn't put it on hold, Couldn't lift it, That didn't save., That did not go through., Revocation recorded, Not all sent.
- **Send** (Pending changes, Home): **Sent 7 of 9** (changes counted, the whole said), **Sent 9**, **Not sent** (none went, or another send was running), **Nothing to send**. When the queue is empty after the send the empty state is the result and no card is drawn (Q6).
- **Colour follows what happens to the person** (G25): red when a named person loses access that reaches a system, amber when a step is left or a state must be read, quiet for what only records, asks, previews or cancels something unsent.

## 12. What an add-on says about a person (addon-contract slice 6a)

One set of generic renderers (`ui/src/components/results/`) draws every member-scope read an add-on answers, by its shape (records, status, activity) and never by what the add-on is. `components/results/copy.ts` holds the sentences; `resultsCopyGuide.test.ts` fails when this table and that file disagree. Every outcome ends on a next step or "Nothing for you to do."; `{name}` is the system's name as the page calls it.

| When | Says |
|---|---|
| A list with nothing in it, to a member | {name} lists nothing for you. Nothing for you to do. |
| A list with nothing in it, to an operator | {name} lists nothing for {person}. Nothing for you to do. |
| A status with no meters, nothing unread | {name} reports no usage. Nothing for you to do. |
| An activity log with no events | No recorded activity on {name}. Nothing for you to do. |
| A read that did not come back: next step, to a member | Try again in a minute. If it keeps failing, ask makerspace staff. |
| A read that did not come back: next step, to an operator | Try again in a minute. If it keeps failing, check the add-on's health on its system page. |
| Usage the add-on could not read, some of it | Some usage could not be read from {name}. |
| Usage the add-on could not read, all of it | Usage could not be read from {name}. |
| Usage the add-on could not read: body, some of it | The usage above is what was read. |
| Usage the add-on could not read: body, all of it | This is not a claim that nothing is used. |
| A meter with no ceiling | no limit |
| A meter's ceiling | of {limit} |
| A record held since a date | Since {date} |
| A record due on a date | Due {date} |
| A records list's column heading, the record's name (sorts the list) | Record |
| A records list's column heading, held since (sorts the list) | Since |
| A records list's column heading, due (sorts the list; the list opens on it) | Due |
| What a screen reader hears after "Sort by", the record's name | name |
| The same, held since | date held |
| The same, due | due date |
| What the add-on adds that Syndra does not know (heading) | What the add-on also says |
| More of it than is shown | …and {n} more |
| One place that was not recording, to a member | {place} did not record you, so nothing from that place appears here, whether or not it happened. Nothing for you to do. |
| Several places that were not recording, to a member | {place} and {place} did not record you, so nothing from those places appears here, whether or not it happened. Nothing for you to do. |
| One place that was not recording, to an operator | {place} did not record {person}, so nothing from that place appears here, whether or not it happened. Switch recording on there. |
| Several places that were not recording, to an operator | {place} and {place} did not record {person}, so nothing from those places appears here, whether or not it happened. Switch recording on there. |
| Under an empty activity list when some places were not recording | Some places were not recording this account, so this is not the same as nothing having happened. See below. |
| A status whose system waits on the person's password, to a member (`needs_password`, any kind) | {name} is waiting for you to set a password. |
| The same, after access was given back (`needs_new_password`), to a member | {name} is waiting for you to set a new password. |
| The same, to an operator | {name} is waiting for {person} to set a password. |
| The same after access was given back, to an operator | {name} is waiting for {person} to set a new password. |
| Who acts on that wait, to a member | Only you can set it. |
| Who acts on that wait, to an operator | Only {person} can set it. |
| Its next step, to a member (no generic place to set it exists) | Ask makerspace staff where to set it. |
| Its next step, to an operator | Nothing for you to do. |
| A system's health, some places keeping no audit log (`unaudited_resources`, any kind but storage; storage names its shares and SMB) (heading) | Auditing is off |
| The same, one place | {place} has auditing off, so a member's activity report on it comes back empty whether or not they used it. Switch auditing on for it in {name}. |
| The same, several places | {place} and {place} have auditing off, so a member's activity report on them comes back empty whether or not they used them. Switch auditing on for them in {name}. |

A record's lateness is the add-on's word (its standing note and next step, for example "Overdue since 3 November" and "Bring it back to the front desk"), never worked out in the UI from a date. The meters that were read stay when some usage was not; empty meters never stand in for "nothing used". Records open in their most logical order, soonest due first (so overdue comes before due soon), then records with no due date, then by name (owner, 13 Nov 2026), and the Record, Since and Due headings re-sort the list (`SortHead`; a record with no date in the column in force always sits last). Meters and uncovered places stay alphabetical (case aside), since a place's name is what a person looks up. Where a sentence differs by reader it is one row per reader, and the code takes the reader (`Reader` in `copy.ts`) rather than choosing words inline. The storage kind says "shares" for the same places in `kinds/storage/ActivityCoverage.tsx`.

## 13. How fresh a read is (addon-contract slice 6b)

Every read of a system carries when it was read, and an add-on may answer from its own copy (feature `freshness`). The sentence and the one control that is its next step come from `components/results/copy.ts` (the read line) and `lib/outcome.ts` (a refusal); `freshnessCopyGuide.test.ts` fails when this table and those files disagree. The words on the control are the product's: **Read again**, and **Reading** while it runs. `{name}` is the system's name as the page calls it, `{age}` is "4 min ago", `{n}` whole seconds, `{time}` a clock time. A page load and a poll never ask the system itself; only the control does.

| When | Says |
|---|---|
| A copy the add-on kept (the control is the next step) | {name} was read {age} |
| Read again, or a page load, refused inside the cooldown, with a copy or without (the control waits, then the line above; this is the whole message, there is no refusal block and no "nothing was changed", because nothing was read); and a "Check now" pass skipped inside the cooldown that is not going again by itself (a second skip, or **Stop waiting**), followed by its step | {name} was read moments ago; you can read again in {n} s |
| That "Check now" step, while the count runs | Press Check now again when the count ends. |
| That "Check now" step, once the count is over | Press Check now again. |
| Read again failed for any reason but the cooldown (the line stays as it was; nothing was read, so the failure is said beside the press, in the outcome every refusal wears: under the line on a single-card page, above the cards where one press refreshes several, as on the storage, member-system and person-systems pages) | **Not read**, then the failure's own sentence and step (`failureMessage`, never a status code) |
| The system cannot be reached, to a member (no control) | {name} can't be reached right now; this is what it said at {time}. Try again in a minute. If it keeps failing, ask makerspace staff. |
| The system cannot be reached, to an operator (no control) | {name} can't be reached right now; this is what it said at {time}. Try again in a minute. If it keeps failing, check the add-on's health on its system page. |
| "Check now" or a removal refused inside the cooldown, waiting to go again by itself, once: the reason under the control, which is off until then (the **Stop waiting** control beside it stops it, and the refusal is then shown as the rows around this one say; so is a second refusal) | {name} was read moments ago; trying again by itself in {n} s |
| A removal refused inside the cooldown (a write; the one place a refusal block is shown): the refusal | That system was read moments ago, so nothing was changed |
| The same refusal: its next step, counting down | You can try again in {n} s. |
| The same refusal: its next step once the count is over | Press the same button once more. |

A 429 is a cooldown only when it carries the code `FRESH_READ_COOLDOWN` (a proxy's own 429 is an ordinary failure). The count starts from the add-on's `retry_after` (or the Retry-After header), from when the answer arrived, and is a deadline, never a tally of ticks: leaving the page and coming back does not restart it, and a second refusal does. A copy the add-on kept is drawn neutral (grey dot, faint text) at any age, because it is the normal state. A cooldown is amber when the reader caused it, and a cooldown carried in the data always is (only a press reads fresh); a page load inside somebody else's wait is marked as such at the load site and is neutral, like a copy. The colour is chosen by what the line says: the cooldown while it counts, then a copy is neutral when it is not current and anything else is drawn by its age. An unreachable system stays amber. Every cooldown counts from when its answer arrived (the query's `dataUpdatedAt`, or the time of the refusal), wherever it is drawn. The control is off, with the line beside it as its reason, until the count ends. "Check now" and a removal refused inside the cooldown wait the count out and go again by themselves, once (RFC 9110 Retry-After), never longer than a minute, with **Stop waiting** beside the line; a second refusal is shown as the rows below say. A read that is only a copy keeps every binding action blocked (Adopt stays off until Read again returns a current read); the unreachable line has no control because only time helps. The words are never "Refresh".

## 14. Acting on things in the world (addon-contract slice 6c)

A member can do something to a thing on a system that an add-on declares `physical` (today, `item.checkout`): press the action, see what will happen, press **Confirm**. The page knows nothing about items; it draws the add-on's declared actions and parameters. `components/actions/copy.ts` holds every sentence; `actionsCopyGuide.test.ts` fails when this table and that file disagree, and the lint guard refuses an inline sentence in `components/actions/*.tsx` (as in section 12). `{param}` is the parameter's name in words ("item id"), `{n}`, `{limit}` and `{unit}` come from the refusal's details; the value a member typed is never in a sentence or a message the server sends. Every outcome ends on a next step or "Nothing for you to do."

**Nothing here may suggest the member caused what is not theirs.** A system that does not answer, a record still being settled, an item someone else has: each says what is true about the system or the item, never "you failed", "you forgot" or "you chose wrong". The words are **Done**, **Nothing changed**, **Not done**, **Checking** and **Not sure yet**; a refusal's word is always **Not done**, and the page words it from the error code (`refusal` in `copy.ts`), never from the server's message.

| When | Says |
|---|---|
| The form | Say which one. Nothing is sent until you confirm. |
| The id field's hint | Type the id on its label, or scan it. |
| The camera button (only where the browser can read labels) | Scan with camera |
| The camera dialog: title | Scan the label |
| The camera dialog: body | Hold the label in front of the camera. The id is filled in when it reads it. |
| The camera is starting | Starting the camera |
| The camera cannot be used | The camera could not be used. Type the id instead. |
| The preview's button | Show what will happen |
| The preview: lede | This is what will happen. Nothing has been sent yet. |
| The preview: under the buttons | Nothing is sent to {name} until you press Confirm. |
| The preview: they already have it (no Confirm) | You already have this, so there is nothing to confirm. Nothing for you to do. |
| The preview could not be read: title | The preview could not be shown |
| The preview could not be read: body | {name} answered, but Syndra could not read what it said. Nothing was sent. |
| The preview could not be read: next step | Go back and try again. |
| The confirm's button | Confirm |
| The action while their last one is still being settled (the button is off, this is its reason) | Your last one is still being checked. Wait for it before trying again. |
| The same, once it is still in doubt after an hour | We still can't tell whether your last one went through. Ask at the desk. |
| It went through | It went through |
| It was already theirs | You already have this |
| The system did not do it | It did not happen. Nothing was changed |
| The system did not do it: next step | You can try again. |
| The answer was lost: the sentence | We're checking whether it went through |
| The answer was lost: the detail | It was sent, and the answer did not come back. |
| The answer was lost: next step | Nothing for you to do. This page checks again on its own, and Syndra will not send it again. |
| The answer was lost and the last ask did not get through | We could not check just now. This page tries again on its own. |
| The answer was lost and no record of it can be found: the sentence | We can't tell yet whether it went through |
| The answer was lost and no record of it can be found: the detail | It was sent, and the answer did not come back. |
| The answer was lost and no record of it can be found: next step | Reload this page in a minute to see where it stands. Do not try again before then. |
| Still in doubt after an hour: the sentence | We still can't tell whether it went through |
| Still in doubt after an hour: the detail | Staff have been told. |
| Still in doubt after an hour: next step | Ask at the desk. |
| Unknown id | Nothing matches that {param}. Nothing was changed. Check the label and type it again. |
| Their roles do not allow it | Your roles do not allow this for that {param}. Nothing was changed. Ask makerspace staff, or ask for access in Requests. |
| Someone else has it | Someone else has that one. Nothing was changed. Pick another, or ask at the desk. |
| At their limit | You are at your limit: {n} of {limit} {unit}. Nothing was changed. Return one first, then try again. |
| Their last one is still open | Your last one is still being checked. Nothing was changed. Wait for it before trying again. |
| Refused for a reason it did not give | That system refused this and gave no reason. Nothing was changed. Ask makerspace staff. |
| No role reaches the system | None of your roles reaches this system. Nothing was changed. Ask for access in Requests. |
| Their account is not made | Your account here is not made yet. Nothing was changed. Nothing for you to do. Syndra makes it. |
| The system is paused | Changes on that system are paused. Nothing was changed. Try again later. If it stays paused, ask makerspace staff. |
| The system cannot do it now | That system cannot do this right now. Nothing was changed. Try again in a minute. If it keeps failing, ask makerspace staff. |
| The system does not offer it | This system does not offer that. Nothing was changed. Reload the page to see what it offers now. |
| The system is not answering, the preview or the action (503 `NOTHING_SENT`; the sentences of section 19) | Nothing went out. {system} isn't answering right now. Try again when {system} answers. |
| Syndra could not check their last one | We could not check on your last one. Nothing went out. Try again in a minute. |
| Too many tries | That was tried too many times in a short while. Nothing was changed. Wait a few minutes, then try again. |
| Too many requests (the shared per-member limit) | Syndra is getting too many requests from you right now. Nothing was changed. Wait a minute, then try again. |

The dialog is one dialog: the form, the preview, the camera and the result are its steps, never a second sheet on top. A confirm is sent once. When its answer is lost the page asks `GET .../operations/{id}` every 5 s (the server limits a member to 60 a minute) until it settles; it never sends again, and the action stays off while any confirm of theirs is open, on a reload too. A refusal that leaves something to fix (unknown id, taken, a limit) keeps a **Back** to the form.

**On the operator's list (Waiting on you).** A checkout whose answer was lost, once it has been in doubt for an hour, is a row like every other unconfirmed change: it says what was asked, **Ask at the desk whether {item} went out to {person}. If it did, it happened.**, and takes the same two answers. `checkoutWording` in `copy.ts` holds those words.

| Row | Says |
|---|---|
| What was asked | Check out {item} to {person} |
| The question | Did {item} go out to {person}? |
| How to tell | Ask at the desk whether {item} went out to {person}. If it did, it happened. |
| It happened | {item} went out to {person}. |
| It didn't happen | {item} did not go out to {person}. |
| After "It happened" | {item} went out to {person} on {name}. |
| After "It didn't happen" | You recorded that {item} did not go out to {person}. |

**Assigning an account, and letting one go, on the same list.** An assign (`account.adopt`) or a stop-tracking (`account.release`) whose answer was lost waits here too, unless the system's own record settles it (addon-contract 6.3r). Syndra's lists of accounts read Syndra's copy of the binding, which changes only when the system confirms, and a person's answer records the answer alone. So How to tell never points at those lists: the next step is to do it again, which the system answers when it already happened and refuses for an account someone else now holds. Every answer ends with a next step. `wording` in `components/targets/UnconfirmedChanges.tsx` holds those words; `{account}` is the account's name, or "{person}'s account" when the record has none.

| Row | Assign (`account.adopt`) | Let go (`account.release`) |
|---|---|---|
| What was asked | Assign {account} to {person} | Let go of {person}'s account on {name}, keeping it |
| The question | Did {name} assign {account} to {person}? | Did {name} let go of {person}'s account? |
| How to tell | Syndra's lists change only when {name} confirms, so they can't tell you. Assign {account} to {person} again. If it already happened, {name} says so and Syndra lists it then. If someone else holds it now, {name} refuses. | Syndra's lists change only when {name} confirms, so they can't tell you. Stop tracking {account} again. If it already happened, {name} says so and Syndra stops listing it then. |
| It happened | {name} assigned {account} to {person}. Syndra lists it once you assign it again. | {name} let go of {account}. Syndra stops listing it once you stop tracking it again. |
| It didn't happen | {name} didn't assign {account}. | {name} still holds {account} for {person}. |
| After "It happened" | You recorded that {name} assigned {account} to {person}. Assign it again to have Syndra list it. | You recorded that {name} let go of {account}. Stop tracking it again to have Syndra stop listing it. |
| After "It didn't happen" | You recorded that {name} didn't assign {account} to {person}. Assign it again if {account} should be {person}'s. | You recorded that {name} didn't let go of {account}. Stop tracking it again if Syndra shouldn't manage it. |

## 15. What has been used (addon-contract slice 6e)

An add-on that reports statistics (feature `stats`) gets the same four surfaces with no code of its own: the member's card **What I have used**, the same card on a person's page, the target overview's totals, and Insights, Usage. `components/usage/copy.ts` holds every sentence; `usageCopyGuide.test.ts` fails when this table and that file disagree, and the lint guard refuses an inline sentence in `components/usage/*.tsx` (as in sections 12 and 14). Syndra's own sentences only: what the add-on wrote (a metric's label, a breakdown's name and value, a gap's reason) is escaped, capped (label 60, value 40, reason 120 characters) and, inside a sentence, put in quotes; this table never holds it. `{value}` is a number in its unit's words ("18.4 GiB", "3 items"), `{day}` a makerspace day ("9 Nov", with the year when it is not this year's; never "UTC"), `{range}` days ("8–9 Nov"), `{where}` a breakdown (`Area: “ring”`). Every card ends on a next step or "Nothing for you to do."

**A day nobody could count is not a zero.** It is hatched in the chart, the line breaks there, its hover says "couldn't count", and the card footnotes it with the add-on's reason. A counter's day with nothing in an observed window is a real 0 and is drawn as one; a day after the last one counted (`counted_through`) is not yet counted and is left blank, never 0. Each window is named from the day the backend read it from (`window_30d_from`, `window_12m_from`): the window's own first day, or the first day Syndra keeps for a person (`kept_from`, the operator's retention of N days counting today, so today − (N − 1)) when that is later. A window retention starts later is "in the last {n} days", n counted from its start to today, today included; a 12-month window it does not cut is "in the last 12 months"; when both start on one day the year line is not said twice. **A day before the record is not a gap either** (A-23 Q1, slice 7s): a day before the add-on began counting (its gap of kind `began`, which the add-on labels and Syndra never infers from the reason), or before what retention keeps, has the window's faint baseline only, never a hatch and never a zero; the record's strong baseline starts at a small tick, its hover says "before counting began" (or "kept for only {n} days"), and the card's end row says "Counting began {day}" or "Kept for only {n} days on this system". A window the record starts later is "in the last {n} days", as a retention start is. The gaps are said once per card, in one fold that starts closed ("What wasn't counted"), merged across the card's metrics where range, breakdown and reason are the same. A line joins only adjacent days that have a value: a gauge is never interpolated, and a value standing alone is a dot. **Ordered, never ranked** (the owner's ruling of 14 Nov 2026, superseding "Insights shows how many people and a spread, never who"). For operators, Insights shows each breakdown's spread and then **who**: every person with a value in the last 12 months, by the directory's name (never the id), linking to their page, in a table ordered by the last 30 days, largest first, whose headings re-sort (Person, Last 30 days, Last 12 months; a number's first press is largest first, as Operations' time is newest first). The spread has no floor: one person is still a spread. No sentence here, and no word in the renderers, says top, most, worst, best, highest, lowest, leader or rank, of people or of systems: the table is ordered, never labelled by place (`usageCopyGuide.test.ts` reads the files for those words). A member never sees another person's name, and their own hides nothing of theirs: on their own card a line whose breakdown the add-on wrote with someone else's name in it is left out and counted, and a gap that names someone else reads "The add-on's reason named a person." (the backend's sentence, quoted like any reason), on its own line. A series is never added to another.

| When | Says |
|---|---|
| The member's card: title | What I have used |
| The operator's card on a person's page: title | What {person} has used |
| A counter over its window | {value} in the last 30 days |
| The same, over the year | {value} in the last 12 months |
| The same, when retention starts either window later (n: its start to today, today included) | {value} in the last {n} days |
| A counted metric with no series | Nothing counted in the last 30 days |
| The same, when a gap falls in the 30 days (a share they can open that was not counted: its reason is in the fold) | Not everything could be counted in the last 30 days |
| A member's own card: a line left out because the add-on named a person in it, one | 1 more line is not shown here, as the add-on named a person in it. |
| The same, several | {n} more lines are not shown here, as the add-on named a person in them. |
| A gauge's latest value | {value} on {day} |
| A gauge with no value in the window | No value in the last 30 days |
| A level's change over the record, up (its latest value against its first counted day) | Up {difference} since {day} |
| The same, down | Down {difference} since {day} |
| The same, within rounding (the two read the same) | Unchanged since {day} |
| A level drawn against its limit (the home folder's month, under its meter): the line's word | {limit} limit |
| The card's one fold: its heading | What wasn't counted |
| The fold's list, its name for a screen reader | Couldn't count these days |
| Gaps: one line, with its breakdown | {range}, {where}: {reason} |
| Gaps: one line, for the whole metric | {range}: {reason} |
| The end row of a person's card, when a window starts at what retention keeps | Kept for only {n} days on this system |
| Gaps: under the lines (the hatch is the mark, on columns and lines alike; a day after the last one counted is blank) | A striped day was not counted. Neither it nor a day not counted yet is a zero. |
| Gaps: in place of the reason, when the add-on gave none (unquoted; the gap is kept as unread) | no reason given |
| The end row, when the record starts inside the window | Counting began {day} |
| A metric not collected yet | Not counted yet |
| A card with such a metric: its step | Nothing for you to do. The numbers appear here once Syndra has counted. |
| The add-on reports no statistics (target overview; a member or person page shows nothing) | This add-on does not report statistics. Nothing for you to do. |
| Syndra could not read its own numbers | Syndra couldn't read these numbers just now. Reload this page to try again. |
| Target overview: region title | What has been used here |
| Target overview: lede | Totals for everyone who used it, over the last 30 days and the last 12 months. One person's numbers are on their page. |
| When the last count ran (the totals card's end row) | Last counted {age} |
| The totals card's step, on a system whose metrics include a per-person one (a system with none ends on "Nothing for you to do.") | Nothing for you to do. Who used what is in Insights. |
| The same, on a storage system (the owner's ruling of 18 Nov 2026; the storage kind supplies it, `kinds/storage/captions.ts`, so no other kind says "share") | Nothing for you to do. Who used each share is in Insights. |
| The storage card's account row, member's own and staff's view of a person, when the account can administer the system itself (a role from any privilege, or sudo of its own; `administers` in any kind's status; `results/copy.ts` administersLine, said by the storage card and the generic status alike, addon-contract 11.1 and 11.4). Syndra adopts it and sets its password like any other account; this line is all it says (Owner, 29 Dec 2026) | This account is a {system} admin: it can do more than this card shows. |
| The member's storage card: a place they can change that TrueNAS does not count on its own (`not_counted: "folder"`, `kinds/storage/captions.ts`) | Not counted on its own |
| The same, a folder that is encrypted and whose key is not loaded (`not_counted: "locked"`): said as the folder, never as their account, with who can unlock it (section 1, "Ask makerspace staff" is a next step; never "the NAS") | Not counted: this folder is encrypted and locked. Ask makerspace staff to unlock it. |
| Its link, to Insights, Usage at this system | Open Usage |
| Accounts Syndra does not manage, one | {n} account Syndra does not manage also used it. It is in the totals. |
| Accounts Syndra does not manage, several | {n} accounts Syndra does not manage also used it. They are in the totals. |
| The retention control: title (the target overview, under the totals; the one place it is set) | How long per-person numbers are kept |
| The retention control: the field | Days |
| The retention control: its hint, which is the one statement of what is set | Per-person numbers are kept for {days} days. Totals are kept for 5 years. |
| The same, when an operator shortened it | Per-person numbers are kept for {days} days, as an operator set. Totals are kept for 5 years. |
| The retention control: save | Save |
| The retention control: back to the ceiling (only when a shorter value is set) | Keep the full 400 days |
| The retention control: nothing to save | Type a new number of days first. |
| Shortening asks first, in a dialog: its title | Keep per-person numbers for only {n} days? |
| Shortening asks first: the dialog's words | Per-person numbers older than {n} days are deleted within a day, and cannot be brought back. Totals stay for 5 years. |
| Shortening: the button that does it (the destructive fill) | Delete numbers older than {n} days |
| Shortening: the button that does not | Keep them |
| The retention control: the word on the result | Saved |
| The retention control: the result | Per-person numbers older than {n} days are deleted within a day. Totals stay for 5 years. |
| What the last count did not keep: one line per metric, in the card's fold, Advanced only | {metric}: the last count did not keep {reason}. |
| a value for a day that is not a whole day, one | {n} value that was not for a whole day |
| a value for a day that is not a whole day, several | {n} values that were not for a whole day |
| a value or gap that is empty or below zero, one | {n} value or gap that was empty or below zero |
| a value or gap that is empty or below zero, several | {n} values or gaps that were empty or below zero |
| a per-person value for a number that is not per person, one | {n} per-person value for a number that is not per person |
| a per-person value for a number that is not per person, several | {n} per-person values for a number that is not per person |
| a value for an account Syndra does not manage, one | {n} value for accounts Syndra does not manage |
| a value for an account Syndra does not manage, several | {n} values for accounts Syndra does not manage |
| a value with a breakdown the add-on did not declare, one | {n} value with a breakdown the add-on did not declare |
| a value with a breakdown the add-on did not declare, several | {n} values with a breakdown the add-on did not declare |
| a value older than Syndra keeps, one | {n} value older than Syndra keeps |
| a value older than Syndra keeps, several | {n} values older than Syndra keeps |
| a value from more series than Syndra keeps, one | {n} value from more series than Syndra keeps |
| a value from more series than Syndra keeps, several | {n} values from more series than Syndra keeps |
| Insights: tab | Usage |
| Insights: lede | How much of each thing is used across the makerspace: how it spreads over the people who used it, and what each of them used. Only operators see this. |
| Insights: the window | The last 30 days, from {day} |
| Insights: how many people, one | 1 person |
| Insights: how many people, several | {n} people |
| Insights: a system that keeps fewer days than the window | Over the last {n} days only, as that is how long this system keeps per-person numbers. |
| Insights: a system that keeps fewer days than the 12 months | The 12-month numbers are over the last {n} days only, as that is how long this system keeps per-person numbers. |
| Insights: a breakdown with people from the 12 months only (no spread, no bar) | Nobody used it in the last 30 days. |
| Insights: each breakdown's people, the table's name for a screen reader | {what}: each person's numbers |
| Insights: the people table's headings | Person |
| The same | Last 30 days |
| The same | Last 12 months |
| Insights: a gauge with no value in the last 30 days, in its cell | No value |
| Insights: what the id beside a person the directory could not name is (its copy control's name; the label is "Unknown account", never the id) | account id |
| Insights: the spread | Half are at {p50} or under; nine in ten are at {p90} or under. |
| Insights: nothing reports | No system reports per-person statistics yet. Nothing for you to do. |
| Insights: its step | Nothing for you to do. One person's numbers are on their page in People. |
| Insights: the link | Open People |
| Insights: loading | Loading the usage |
| Insights: could not read | Couldn't read the usage. |
| Insights: freshness subject | The usage |
| A chart's hover, a day with a value | {day}: {value} |
| A chart's hover, a day nobody could count | {day}: couldn't count |
| A chart's hover, a gauge's day with no new sample | {day}: no new value |
| A chart's hover, a day Syndra no longer keeps | {day}: kept for only {n} days on this system |
| A chart's hover, a day after the last one counted | {day}: not counted yet |
| A chart's hover, a day before counting began | {day}: before counting began |
| The section's readout, when the section has several rows (the row's name, then the day's words) | {name}, {day}: {value} |
| A chart's description for a screen reader | {what}, day by day over the last 30 days |
| The same, with gaps | {what}, day by day over the last 30 days. Days that could not be counted are hatched |
| A unit's group heading, count | Counts |
| A unit's group heading, items | Items |
| A unit's group heading, bytes | Sizes |
| A unit's group heading, seconds | Durations |
| A unit's group heading, grams | Weights |

One meter draws every "used of limit" in the product (`components/ui/Meter.tsx`): 90% and over turns it warn and writes "nearly full" beside the bar, the limit itself writes "full", and the word is never left to the colour. A statistic never draws a meter of its own (A-23 Q4): the home folder's month sits under the storage card's meter, its band scaled to the limit that meter is over ("{limit} limit"), and the usage card on those pages leaves that metric out, so it is said once. Units are the registry's (`registry/units.json`): count plain, items "3 items", bytes in binary steps with one decimal ("18.4 GiB", as the storage card says it); a limit, an amount someone set, is whole when exact and goes no higher than GiB ("50 GiB", "1.5 GiB", "1024 GiB"), as the add-on says it in a plan (6.10d-5). A limit is written without thousands grouping and with the locale's decimal separator ("1023.5 GiB"). A used amount beside a limit stops at GiB too ("1536.0 GiB of 2048 GiB"). The dialog that takes a limit asks in GiB. Seconds read as minutes or hours, grams as g or kg. Owner-pending: the dialog's inputs ("GiB", field "Limit in GiB"); its error "Say how large the limit is, in GiB."; limits never above GiB ("1024 GiB"); "-1 B now". A band is scaled to the limit Syndra **read** (the storage card's number); with none read, or a limit of 0 ("no limit"), it is on its own scale with no limit line, never a guessed one. Rows are in the order the backend sends them (alphabetical by label, then by breakdown).

## 16. The system page, after the visual check (addon-contract slice 7r)

| Where | Sentence |
|---|---|
| Operation label, `account.purge` (generic: every system shows it and the manifest gives an operation no description, so it says nothing of what a system does with files; TrueNAS's `user.delete` removes the account and its `.ssh` keys, never the home directory: middleware TS-25.10.7 `plugins/account.py` `do_delete`) | Deletes an account |
| Operation labels with no storage verb | `password.set` Lets a member set their own storage password, never logged; `holdings.list` Reads what a member holds; `item.checkout` Records that a member took an item |
| Removing dormant accounts, what it costs | The accounts cannot be brought back. They held {size} on {name} when it was last read. (Unknown size: The accounts cannot be brought back. Syndra cannot see how much they held on {name}.) Says nothing of what a system does with what they held; the backend's confirmation text is the first sentence alone. |
| An unconfirmed delete | Did {name} delete {who}'s account? Yes: {account} is gone from {name}. No: {account} is still on {name}. |
| Choosing where home folders go, before a choice | Placeholder Choose a folder…; the primary Use this folder is off, reason Choose a folder first.; the lede ends The same folder is used for every role on {name}; each role does not get its own. |
| A role's holders, on its mapping row | {n} people hold this role / 1 person holds this role; nobody holds it is said once, as the reason on the convergence button: Nobody holds this role |
| Why an add-on is not active (`lifecycle_note`, one place: `lifecycleWhy`) | startup: It was started this way by its configuration. shutting down: It is shutting down. an unrecognised configured state: Its configured state was not recognised, so it started read-only to be safe. An operator's own words: Somebody set that on purpose: “{reason}”. No reason: Somebody set that on purpose. |
| A last sign-in, in one column (A-10 §6) | Last signed in {10 min ago or 3 hours ago under a day, then 15 Oct} |
| A binding whose account was renamed or replaced outside the add-on's id range (add-on words, shown as written) | The account {was}, recorded for this person, is gone, and its number is now held by a different account, {name}. Stop tracking this person's old account; the next change creates a new one for them. Adopt {name} instead only if it is theirs. ("Stop tracking" is the system page's own control for it, `account.release`.) |
| Two accounts on TrueNAS with the name or number a person's account is recorded under (an operation, the apply and the plan; add-on words, shown as written; slice 7t-1) | More than one account on TrueNAS has the name or number this person's account is recorded under. Rename or remove one of them on TrueNAS, then try again. (The plan says Nothing would change. before the second sentence.) |
| The add-on's own records can't be read (STORE_UNREADABLE; add-on words, shown as written; slice 7t-2), never the store's own error, which names a record by id | About one person (an apply, an operation, an adoption): Syndra's record of this person's account on TrueNAS can't be read. Ask whoever runs Syndra's server to check the add-on's disk, then try again. A plan, about many: Syndra's records of who has which account on TrueNAS can't be read, so nothing was planned. Ask whoever runs Syndra's server to check the add-on's disk, then try again. The account list (/subjects): Syndra's records of who has which account on TrueNAS can't be read. Ask whoever runs Syndra's server to check the add-on's disk, then try again. (The next step, owner, 29 Dec 2026: the same in every records-unreadable sentence, each with its own verb.) |
| TrueNAS changed while the add-on was reading the accounts a person's account is judged by (an apply or operation; 503 TARGET_CHANGED, nothing was sent; add-on words, shown as written; slice 7t-2) | TrueNAS changed while Syndra was reading it. Try again. A member's action answered so (Syndra's words): That system changed while Syndra was reading it. Nothing went out. Try again. |
| A call the version check holds before any write (503 TARGET_VERSION_UNSUPPORTED's detail; add-on words, shown as written; `versionHeld.Error`, `writeUnsupported`; the contract's fixture says the same) | Changed: TrueNAS {version} changed {function}, which this add-on needs, so nothing was sent. Update the add-on. Missing: TrueNAS {version} does not offer {function}, which this add-on needs, so nothing was sent. Update the add-on. Stopped (every held function stopped by its own record, its schema unchanged; design-version-check §12.2): Syndra's add-on stopped {function} after TrueNAS accepted a change twice and didn't make it. Nothing was sent. Check the account in TrueNAS, then press Try again on the system's page. (Owner, 29 Dec 2026.) Both (some changed or missing, some stopped): TrueNAS {version} changed {function}, and the add-on stopped it after a change didn't take. Nothing was sent. Check the account in TrueNAS, update the add-on, then press Try again on the system's page. (Owner, 29 Dec 2026.) "it" when the stopped functions are the changed ones (them for more than one); else the stopped ones are named: …, and the add-on stopped {stopped function} after a change didn't take. (Owner, 29 Dec 2026.) Several functions are named as a list, "a and b", "a, b and c" (`listed`). (Owner, 29 Dec 2026; with several functions in both lists the both sentence carries two "and"s.) Stopped and both carry `details.stopped: true` (contract fixture `error_held_stopped.json`). One builder, `versionHeld.words`, says all three here, in `acted` and in `limitNotSet`. |
| A second mismatch whose record the add-on could not store (500 APPLY_FAILED, whatever the cause: store, mutation log, commit; add-on words, shown as written, the mismatch and the cause in the add-on's log; `errHoldNotStored`) | TrueNAS accepted this change twice and didn't make it. The add-on couldn't record that, so it didn't stop the function. Check the add-on's log, then the account in TrueNAS. (Owner, 28 Dec 2026.) |
| A later call not sent after an apply's first write (5xx APPLY_FAILED, may have acted; add-on words, shown as written, the cause in the add-on's log; `acted`, PR 288) | A held function: TrueNAS {version} changed {function}, which this add-on needs, so the rest of this change was not sent. Update the add-on. (A missing function: TrueNAS {version} does not offer {function}, which this add-on needs, so…, the same after it. A stopped function, or both: the 503's stopped or both sentence with "The rest of this change was not sent." for "Nothing was sent."; Owner, 29 Dec 2026.) Busy (or the version check not answered yet): TrueNAS was busy, so the rest of this change was not sent. The next try sends it. Not reached (a read that dropped, a home check after the create made its group among them): TrueNAS could not be reached, so the rest of this change was not sent. The add-on's own records could not be read (`errStoreUnreadable`): 500 STORE_UNREADABLE, the store's one sentence, never "could not be reached". |
| A home folder limit that failed after the account's write (an applied outcome's detail, after the change's own words; add-on words, shown as written, any error code in the add-on's log; `limitNotSet`, PR 288; the first that matches, in this order; a home that is a dataset of its own matches first, its own row below) | Outside the home locations (a home Syndra reads the limit of and never sets, `homeNotInPlace`, `limitDecision`; a decision, not logged): Home folder limit not set: this home folder is outside the locations Syndra manages, so Syndra leaves its limit alone. The account change above was made. Nothing for you to do. (Owner, 29 Dec 2026; with no account change, its own row below.) Held: Home folder limit not set: TrueNAS {version} changed {function}, which this add-on needs, so the limit was not sent. The account change above was made. Update the add-on; the next apply after that sets the limit. (A missing function: TrueNAS {version} does not offer {function}, which this add-on needs, so…, the same after it. A stopped function, or both: the 503's stopped or both sentence with "The limit was not sent." for "Nothing was sent." (Owner, 29 Dec 2026), then "The account change above was made.", then its next step with "; once that works, the next apply sets the limit." in place of its full stop: Try again sends one waiting row, maybe another account's (Owner, 29 Dec 2026).) Busy: Home folder limit not set: TrueNAS was busy, so the limit was not sent. The account change above was made. The next apply sets the limit. Records unreadable (the add-on's own records could not be read before the limit's write): Home folder limit not set: the add-on's own records could not be read, so the limit was not sent. The account change above was made. Ask whoever runs Syndra's server to check the add-on's disk, then apply again. (Owner, 29 Dec 2026.) Not reached: Home folder limit not set: TrueNAS could not be reached, so the limit was not sent. The account change above was made. The next apply sets the limit. Where the home is could not be read (the shares and datasets, `homeWhereUnread`): Home folder limit not set: the home folder location could not be read from TrueNAS, so the limit was not sent. The account change above was made. The next apply tries again. (Owner, 29 Dec 2026.) Its read failed: Home folder limit not set: its current value could not be read from TrueNAS, so the limit was not sent. The account change above was made. The next apply tries again. Not logged (the add-on's mutation log could not be written, so nothing was sent): Home folder limit not set: the add-on could not write it to its mutation log, so it was not sent. The account change above was made. Check the add-on's log volume, then apply again. Rate limited (a rate-limit answer opens the add-on's breaker for `breakerCooldown`, every call refused until then): Home folder limit not set: TrueNAS turned it away because it was asked too often. The account change above was made. Apply again in {minutes}. ({minutes} is `breakerCooldown` in whole minutes, rounded up: 11 minutes; 1 minute in the singular.) Refused (TrueNAS answered no): Home folder limit not set: TrueNAS refused it. The account change above was made. Check the home folders' dataset on TrueNAS, then apply again. Sent, no answer it could read: Home folder limit may not be set: it was sent and no answer this add-on could read came back, so whether TrueNAS set it is not known. The account change above was made. The next apply reads the limit and sets it if it is still not set. |
| A home that is a dataset of its own, so Syndra does not write its limit (a plan's or an apply's detail, the same words in both, in every case it shows; in place of "Already in the requested state.", which is never said of a limit not held (owner, 29 Dec 2026); `limitOwnDataset`, tasks 6.10d; {limit} is the limit held on that dataset, in the add-on's size format, or none) | Syndra doesn't set this home's limit: it is a dataset of its own. Limit now: {none \| 5 GiB}. Nothing for you to do unless you want Syndra to set it; then make it a plain folder. (Owner, 28 Dec 2026.) |
| A home outside the home locations, wanted a limit (a plan's or an apply's detail, the same words in both; in place of "Already in the requested state.", which is never said of a limit not held; after a plan's change's own words when it has one, the apply's own row above; `limitDecision`, tasks 6.10d-1) | Home folder limit not set: this home folder is outside the locations Syndra manages, so Syndra leaves its limit alone. Nothing for you to do. (Owner, 29 Dec 2026.) |
| A home folder limit a plan could not read (a plan's detail, after the change's own words, in place of "Already in the requested state.", which is never said of a limit nobody read; `limitPlanNote`, tasks 6.10d-3) | Its value unread: Home folder limit not checked: its current value could not be read from TrueNAS. The next apply tries again. Where the home is unread: Home folder limit not checked: the home folder location could not be read from TrueNAS. The next apply tries again. (Owner, 29 Dec 2026.) |
| A role that gives a home folder before anyone chose where home folders go (an outcome's detail; add-on words, shown as written; `homeDecision.note`, `addons/truenas/home.go`) | {username}'s role gives a home folder, and this system has no location for home folders chosen yet, so none was made. (Owner, 29 Dec 2026: "location", never "place".) |
| Why a change to a system waits or stopped (an outbox row's `last_error`, which the pages that give a row's reason show; Syndra's words, the system by its configured name, `addons.SystemNameOf`; slice 7t-3) | Not answered: {system} could not be reached. Changed mid-read (TARGET_CHANGED): {system} changed while Syndra was reading it. Held for the app's version (TARGET_VERSION_UNSUPPORTED): {system} changed something this needs; nothing was sent. Update the add-on. Syndra sends it again by itself. (Background drain off, or a row that waits for you: Then press Send on Pending changes. The same ending as busy's, `sendsAgain`.) Held by a function Syndra's add-on stopped (every held function has its own record and an unchanged verdict, design-version-check §12.2, or the refusal says `details.stopped`; never an unchanged verdict alone, which a reply failing its strict decode also sends; one helper, `versionHeldWhy`, from the report it is given): Syndra's add-on stopped a function this needs after {system} accepted a change twice and didn't make it; nothing was sent. Check the account in {system}, then press Try again on the system's page. Then the same ending, `sendsAgain`. (Owner, 28 Dec 2026.) Held by both (some held function stopped, and some changed, missing, not listed as stopped, or the hold names none): {system} changed something this needs, and Syndra's add-on stopped a function after {system} accepted a change twice and didn't make it; nothing was sent. Check the account in {system}. Update the add-on, then press Try again on the system's page. Then the same ending. (Owner, 28 Dec 2026.) Paused (draining or read-only): {system} is not taking changes right now. Re-read capped (a system-made change's re-plan, `fingerprintFor`): {system} could not be read in full, so nothing was sent. A re-plan not answered says what an apply's does: could not be reached, or busy (`unreachedWhy`); refused for the app's version, the hold's sentence. Refused: the add-on's own sentence and then its next step (`detail`, `consequence`), as written, shown after "{system} refused it:"; with no sentence: {system} gave no reason. (Never the HTTP status, §8.) |
| Check now, when the add-on refused the read itself (`read_refused`, e.g. STORE_UNREADABLE; the add-on's words carry the next step; slice 7t-3) | The check stopped before it concluded anything. {the add-on's sentence, as written: Syndra's records of who has which account on TrueNAS can't be read. Ask whoever runs Syndra's server to check the add-on's disk, then try again.} With no sentence: The check stopped before it concluded anything. It answered and would not serve the read: something to fix rather than wait out. Check {system}'s add-on, then check again. Any other stop: the reason in words (`whyNotChecked`), then Nothing was learned about {system}; try again once it is reachable. Never the reason's code. |
| An add-on older than this Syndra (`addon_outdated`: its `/subjects` says whose no account is; the reconcile pass, the inventory and `/homes` stop; slice 7t-3) | Check now: {system}'s add-on is older than this Syndra, so Syndra stopped checking it. Update the add-on from the same release as Syndra. Then check again. Home and the other reason lists (`whyNotChecked`): Its add-on is older than this Syndra, so Syndra stopped checking it. Update the add-on from the same release as Syndra. Never "try again once it is reachable": waiting does not end it. |
| Home folders whose owner could not be said (`/homes` answered `read: false` with a reason: `addon_outdated`, or whose they are could not be learned; slice 7t-3), the Accounts card | Home folders aren't shown. {whyNotChecked(reason)}. Never homes shown empty, never the reason's code. |
| One account on TrueNAS recorded for two people (`claimed_twice` on /subjects; add-on words, shown as written; slice 7t-2) | The account {name} is recorded for this person and for someone else, so Syndra changes it for neither. Stop tracking it for whichever of the two it does not belong to. |
| An account operation (set or rotate a password, delete, storage status, SMB activity) on a binding that names no account (add-on words, shown as written; slice 7t-1) | The same sentence and next step as the apply's, nothing added: the row above when the number is held, and when the name is: The name {name} this person's account is recorded under is now held by a different account. Stop tracking this person's old account first, then adopt that account only if it is theirs, or rename it on TrueNAS. No account recorded: This person has no account on TrueNAS yet. Gone: This person's account is no longer on TrueNAS. A read that could not tell: This person's account could not be found on TrueNAS. |
| An account that is switched off, nobody waited on (the add-on says why, shown as written; these are the words where it says nothing more) | State Switched off; the add-on's own note only when it says more than the state. Next (operator): If no one in Syndra asked for this, use Check for differences on the system's Mappings page. Next (member): Ask makerspace staff if you did not expect this. |
| An account that is off, said by the add-on (TrueNAS: Binding.WantsEnabled), shown as written | Syndra asked for it off: Nothing for you to do. It stays off while the person it belongs to is on hold or deactivated, or holds no role that reaches {system}. Off though Syndra wants it on: Waiting on makerspace staff, Switched off on {system}, outside Syndra. Makerspace staff can use Check for differences on the system's Mappings page to bring it back in line. Bound to nobody: Switched off, Switched off on {system}. No one in Syndra is assigned to it. Nothing for you to do unless you assign it to a person. Intent unknown (a bound account never applied since wishes were kept): Switched off on {system}; no next of the add-on's, so the line above is Syndra's for whoever reads. The add-on's `next` is shown to the member as well as the operator, so it reads right to both or is empty. |
| Statistics, days before the first collection | Not collected yet: counting began on {day} (the add-on's reason; it keeps The add-on no longer holds these days for days it dropped) |
| Statistics, gaps | One line per reason over the same days: {14–15 Nov}, {Share}: “a” and “b”: {reason}; consecutive days joined; days outside the window shown are not listed |
| The Mappings freshness | One line: the read line (What each group opens was read {age}) when it is shown, otherwise the header's (What each group opens, read from {name}'s folder permissions {age}) |
| Copy button on an id (Clipboard API, or a hidden read-only field and the browser's copy command on plain http, the reader's selection and focus put back) | Copy; Copied; announced as {what} copied. When the browser refuses: it is selected, announced as Couldn't copy {what}: select it and copy |
| The reach card of a paused add-on (the next step to Maintenance, which only Advanced shows) | Button Open Maintenance in Advanced (Basic: switches the view, then goes to it); in Advanced, Open Maintenance |
| The Waiting on you region's lede on a system's page (7t-6: the retired "two records disagreeing" item is gone; a binding conflict is one of the findings) | Things Syndra found and will not settle by itself: an account that differs from what Syndra expects, a change log on {system} that was altered, or a change {system} never answered. Each needs a decision from you. |
| A binding conflict under Waiting on you (`binding_conflict`; the add-on's `detail` then `next`, shown as written; slice 7t-4) | The row is the add-on's sentence and its next step, nothing before them and nothing added to them: whether to adopt the holder, or that the next change makes a new account, is the add-on's `next`, never inferred from the reason. With none: This person's account on {system} can't be matched to one account. Stop tracking it; the next change creates a new account for them. `claimed_twice` adds The other person is {name}. (their name, never an id). `ambiguous` adds Accounts on {system} that hold it: {a}, {b}. The account numbers are Advanced's Technical detail only. A decided row that did not finish: Finish: stop tracking it. |
| The default action on that row (`unbound` = `account.release`, the system page's own control; the reason is required as on every decision; slice 7t-4) | Button Stop tracking. Beside it: Syndra stops tracking this person's account on {system}. Nothing on {system} is changed. (Only what stopping does to the system; the add-on's own next step above it says the rest.) The row then leaves the list. |
| The other answers on that row (slice 7t-7, owner ruling 17 Nov 2026; one choice at a time in the decision form, safest first and preselected, the sentence beside the button that does it; ids never in Basic) | Adoption, only where the add-on marks the holder adoptable (`name_held`, `number_held`): It's theirs: adopt it. Beside it (adoptable means bound to nobody and not the add-on's own, never untouched, so it says what they get): Syndra makes {holder} this person's account on {system}. They get it as it is now: everything already on it, and its password. From now on Syndra manages it, and Syndra's next change for them sets its groups and sharing. If {holder} has changed on {system} since it was checked, nothing is adopted. Where the name was taken (`name_held`) it also says, before the last sentence: Syndra makes {holder} this person's account on {system}. They get it as it is now: everything already on it, and its password. From now on Syndra manages it, and Syndra's next change for them sets its groups and sharing. Their old account, if it is still on {system} under another name, stays there, and Syndra no longer manages it. If {holder} has changed on {system} since it was checked, nothing is adopted. Claimed twice, both people by name: Keep it for {name} (keeping it for the other person is this person's Stop tracking, and is the default). Beside it: {holder} stays {keeper}'s account on {system}, and Syndra stops tracking it for {other}. Nothing on {system} is changed. {other}'s next change sets up an account for them on {system}, or, if their name there is taken, stops and asks you in Pending changes. On every conflict (first for `ambiguous`, whose fix is on the system): Check again, which needs no reason. Beside it: Syndra reads {system} again now, the same check as Check now. Nothing on {system} is changed, and any fix it finds waits in Pending changes. Once the accounts are fixed on {system}, this closes by itself. Inside the add-on's cooldown, the cooldown line of section 13 (the button off until its count ends). Answered, before the list is read again: Checked. Updating… Seen again: Checked just now: {system} still reports this. Fix it on {system}, then check again, or decide it another way. A stopped pass: The check stopped before it concluded anything. {why} Check again once that is fixed. A decided row: Adopted the account for them by {name} · closes when Syndra next checks {system}, or Kept it for them by {name} · closes when Syndra next checks {system}, with If Syndra said this didn't finish, finish it here. Nothing already done is done twice. and the button Finish: adopt it or Finish: keep it for them (the same choice again, on the repair route the 202 names). |
| The add-on's next step when the holder is adoptable (add-on words, shown as written; slice 7t-7) | Number held: Adopt {name} if it is theirs. If it is not, stop tracking this person's old account; the next change creates a new one for them. Name held: Adopt {name} if it is theirs. If it is not, stop tracking this person's old account, or rename {name} on TrueNAS. A stale one is refused when it runs: {name} on TrueNAS is no longer the account you were shown. Check again to see it as it is now. or {name} can no longer be adopted for this person: TrueNAS changed since it was checked. Check again to see it as it is now. A holder two people's records point to (adoptable for neither): Another person's record points to {name} too, so it can't be adopted for either yet. Stop tracking the record of whichever of the two it is not, then adopt {name} for the other. A move sent without the account shown: Moving this person to {name} needs the account you were shown, so that a name given to another account since is never adopted. Adopt it from the conflict under Waiting on you. A release whose account changed: This person's record on TrueNAS now names a different account from the one Syndra meant, so nothing was released. Check again to see it as it is now. |
| Why Syndra stopped sending a change (Pending changes and Unfinished revocations, one helper `stoppedLine`; slice 7t-4) | Out of tries: {system} didn't answer after {n} tries, so Syndra stopped sending it. Zitadel's refusal: {system} refused it: {cause in words}, so Syndra stopped sending it. A connected system's refusal (outbox `wait_reason` `target_refused`; `last_error` is the add-on's words, no prefix): {system} refused it: {its words} Syndra stopped sending it. With no words (no `last_error`, said by the row's `wait_reason`, never by a sentence): {system} refused it and gave no reason, so Syndra stopped sending it. Refused or blocked on the person's binding conflict (outbox `wait_reason` `binding_conflict`, slice 7t-6; `last_error` is the add-on's words, no prefix): the same line as a refusal, {system} refused it: {its words} Syndra stopped sending it. Refused because their account changed after the change was approved (PLAN_STALE, outbox `wait_reason` `plan_stale`, slice 7t-6): {system} refused it: their account there changed after this change was approved, so Syndra stopped sending it. Its stored `last_error`, read wherever a row's own words are shown, names no code and no system and says what happens next: for a withdrawal, Their account changed after this change was approved, so it was not sent. Syndra sends it again on its own after its next check, or asks you under Waiting on you if the change there touched the same thing.; for any other change, Their account changed after this change was approved, so it was not sent. Syndra's next check puts it back in Pending changes, or asks you under Waiting on you if the change there touched the same thing. Any other stop: {system} refused it, so Syndra stopped sending it. A person's binding conflict that still waits (the row's `wait_reason` and a standing `binding_conflict` finding for them on that system, `decideAt`, on Pending changes and on Unfinished revocations alike): the next step is Waiting on you is on {system}'s page. with the link Decide it under Waiting on you (to the system's Waiting on you region); once it is decided or closed, the row's ordinary next step. While that system's findings are read: Looking up what to do next. A stale plan (`planStaleStep`), by the row's `sends_on_its_own`: Syndra sends it again on its own after its next check of {system}, or asks you under Waiting on you if {system} changed the same thing. or It comes back here after Syndra's next check of {system}, or under Waiting on you if {system} changed the same thing. Any other refusal: the row's own next step (Give it again from their page once the reason is fixed.). |
| The account list when the system was not read (503 `TARGET_NOT_READ`; slice 8e) | Section 19's sentence for why, with Read again beside it. No count, no list, no empty state and no date: never Nothing outside Syndra. for a list that was not measured. Where Home or the Check now line names a reason Syndra has no words for: {system} could not be checked, and Syndra has no words for why. (Where no system precedes it: It could not be checked, and Syndra has no words for why.) |
| Section jumps | A page with a sticky section band (`#app-scroll:has([data-section-band])`) keeps `--section-band` of room above what a link, a focus or a glide lands on; `glideTo` reads the scroller's own scroll padding and the target's own scroll margin, as the browser does |

Basic hides the machine's words (ids, Maintenance, What the add-on also says, a finding's exact sides, the Merge findings term) and never a section: see `basic-advanced-ia` design.

## 17. Density and alignment (D-1, pass 2: every action in its seat)

A row's action sits in its right seat, so its label is the verb, not the row (D-1 §4 rule 8): the row already says the name. One label changes and one column heading is added; nothing else the five passes move changes a word. The owner's answers (18 Nov 2026) and their fix round add the rows after Status.

| Where | Words |
|---|---|
| Holds due, the button on each row (§5 #25: one width for every row's button) | Lift the hold. Its accessible name keeps the row: Lift the hold on {label}. While it retries: Try again. |
| Accounts on a system's page, the column heading over each account's standing (§5 #39) | Status |
| A system's settings card, its first row (owner, 18 Nov 2026, Q4; the Name region is gone) | Label: Name. Value: the name, then what members see, the first half of the name hint ("Members see it as TrueNAS, the product's own name."). Its button: Change name, which opens the one rename dialog, titled What members see it called, whose field keeps the whole hint, Save name, Use the default name and the result (Named. Members see it as {name}. Nobody's access changed.). |
| Accounts on a system's page, a healthy row with nothing to do (owner, 18 Nov 2026, Q5; the next-step rule above) | Its state only (Ready to use); no step. Every other row keeps its step, a usable account still waiting on someone among them. |
| A system's settings card, Home folders while the settings are read (a storage system) | Two quiet lines (… and a skeleton line), its button's seat held. |
| A system's settings card, Home folders when the settings did not come back (a storage system) | Could not be read. Try again in a minute. If it keeps failing, check the add-on's health under Whether changes can land. Its button: Try again. |
| The section pill while scrolling, the section you are in | Marked by a tint over the pill (FilterPills' selection), in both themes. No words change. |

## 18. The craft, wave 1 (A-24, owner 18 Nov 2026)

The foundation changes how things move and where a figure leads, and adds four pieces of words. No joke, no celebration, no line that rotates (Q17).

| Where | Words |
|---|---|
| Go to, with nothing typed, the group above Pages (§8 warm, Q13) | Lately. Its rows are the rows the groups below would list, in their own words; no sentence says they are remembered. |
| Go to's footer, beside Esc (§8, §11.5) | While something is typed: Esc clear, then close. Empty: Esc close. |
| Go to, the line under a row's name (§8, found on staging) | One label per row, never said twice: a page of its own in the rail has none (its kind, Page, is on the right); a page in a group, its group (Access, Review, System); a person, their title and team or their address; a project or a bundle, its roles (2 roles); a role, its project; an app, its project, or none. |
| Trends, a figure that opens its list (§10 warm, §11.12), its accessible name | {label}, {figure}: open {list}. Drift waiting, 4: open Drift. People who left and still hold access, 2: open People. {role}, 3 people: open People. A zero has no link. |
| A system's usage card, a per-person figure (§10 warm), its accessible name | {its sentence}: open Usage in Insights. 7 in the last 30 days: open Usage in Insights. |

### Wave 2 (A-24 §4.1, §5, §6, §7)

| Where | Words |
|---|---|
| A give's or a direct revoke's result, the change's trail under it (§5) | Named, for a screen reader, On its way to Zitadel; each step read as Step n. Settled: Recorded in Syndra. · Sent to Zitadel. · In Zitadel. (a give) or No longer in Zitadel. (a revoke), with Read back at {HH:MM}. under the last. Open: Not sent to Zitadel yet. · Not in Zitadel yet. (a give) or Not removed from Zitadel yet. (a revoke), and Not read back from Zitadel yet. once it was sent. Never drawn for a refusal, or where a step cannot be observed. While the act is on its way (7w-6, frame 14), the route's names as labels, each beside an open ring and with no full stop: Recorded in Syndra · Sent to Zitadel · In Zitadel (or No longer in Zitadel). The ring says not yet seen, so no label claims anything (even Recorded, which is unobserved until the answer); never Not recorded in Syndra yet., which would claim the opposite unobserved. |
| Check now on a system's page, past ten seconds (§6) | Still reading {system}. Never You can leave this page: the check's result is gone if the page is left (A-24 §13). |
| Home's all-clear, closed by the reader's own act, once a day (§4.1 vivid) | No new words: Nothing here needs you. takes the heading size. No celebration, no joke, no count (Q17). |
| Revoke direct access, when nothing waits (A-24 §13: nothing says what doesn't happen) | Revoked. Direct access to {role} revoked. Zitadel took it (this role's own row applied): Nothing else was supplying it, and Zitadel took the revocation. It has not been read back yet. Not taken: Nothing else was supplying it. The revocation is not in Zitadel yet. Never the access is gone: the trail under it says when it is read back. |
| Revoke on a connected system's page, the result (A-24 §13) | The password is replaced at once and the lock is queued, so the word is On its way (a revocation that sends itself), never Revoked while anything of it is queued; its sentence and its disclosure are the backend's (`revokeCopy`). Revoked only when nothing of it is still on its way. Partly done when the password could not be replaced. |

### Wave 3 (A-24 §3.1, Q5, §9, Q18)

| Where | Words |
|---|---|
| Home's term line, one of the head's lines (§3.1, Q3) | Plain text: {Name} term, day {n} of {total} · Ends {day}. Its track alone is named, and only when something ends on it: Access ends for {count} people on {days}. (the count in words, the days as the date line writes them). Each amber mark reads its own day under the pointer: Access ends for {count} person/people on {day}. No line between terms. |
| A person's page, the line under the name, in the lede's seat (§9, Q10) | Holds {n} roles across {m} projects. / Holds {n} role(s) in {project}. / Holds no roles. (counted as the People row counts). Then, no more than one: {Role} in {Project} ends today / tomorrow / in {n} days. (never for a role a second source also gives) · Not in Zitadel: {Role} in {Project}. (Not in Zitadel: {n} roles they were given.) · {Role} in {Project} is on its way to Zitadel. ({n} roles are on their way to Zitadel.) With no count to say (loading, or Zitadel's read missing, failed or cut short): Checking what Zitadel shows. The page's own read warning says which. Its dot is the ladder's (7w-6): amber when it names an end or a role not in Zitadel, grey otherwise, none while checking. |
| A person's page, access over time (§9 vivid, Q11; operators, Advanced) | Title Access over time, note This year. Caption: Each line runs from the day a role was given to the day it ended. What they hold today is read from Zitadel; the dates are Syndra's records. (cut short, it adds: Only the latest 500 changes are drawn; earlier ones this year are left off.) A line, the same seen and heard: {Role} in {Project}. Under it, in the fine size: Since {day} · ends {day} / {day} to {day} / Since before this year / Until {day} (began before the year) / Start not on record / Start not on record · ended {day}, with the standing's own words when given and not held (· Not in Zitadel). The picture is one image, named as the board names it: {Count} roles this year. {Count} are held today. (None are held today.) Heard, one sentence a line: {Role} in {Project}, given {day} / given before this year / start not on record, then held today / the standing's words / ended {day}, then ends {day}; runs joined by ;. Axis: every term's name where it starts, Today. Nothing: No roles given, ended or held this year. Failed: Couldn't read access over time. Never a day put where no record gives one. |
| Network storage, the sentence under the meter (Q18) | Plenty of room. (under half) · {left} left. (the meter itself says nearly full past 90%) · nothing at the limit, where the card's Full. line says it. |
| Home's light and the rail's mark (§3.1, Q5) | No words: both are hidden from assistive technology; the greeting, the date line and the rail's own counts say what they show. The mark changes only while Zitadel isn't answering (amber, breathing). |

### Wave 4 (A-24 §3.3, §3.2, Q9)

| Where | Words |
|---|---|
| My access, the card of a project whose access began today, on the first visit after it starts (§3.3, Q6) | Its note: From today. (The line under the greeting already says "From today, you can use {projects}."; the card's light has no words and is hidden from assistive technology.) On the next visit the card has no note. |
| Home, the first arrival of a sign-in (§3.2, Q4) | No words: a pool of the hour's light crosses behind the greeting left to right and the hour's pool settles in, hidden from assistive technology; the page reads as on any visit. |
| Empty states, plates (§7, Q9) | No words: a plate is hidden from assistive technology; the sentence beside it says everything. |

## 19. When a system is not answering (addon-contract slice 8e, design §13.1)

Two outages, never one word: the add-on itself (only Syndra can know it) and the app behind it (only the add-on can know it, so its own sentence comes first where it gave one). An operator is told which side is down and what to check; a member reads one sentence for both, since which box is down is not theirs to fix. Every sentence ends on its next step, or on "Nothing for you to do." A read with nothing to give shows this sentence and nothing else: no count, no empty state, no date. The UI's words are `whyLine` (`components/results/copy.ts`), the backend's `whySentence` (`handlers/not_read.go`), which writes a 503's `message`; `whyCopyGuide.test.ts` and `TestTheCopyGuideSaysEverySection13Sentence` hold both to this table. `{system}` is the system's name, `{product}` the product its add-on fronts (the system's name when the manifest names none), `{n}` whole seconds.

| Reader | Reason | Cause | Wait | Says |
|---|---|---|---|---|
| operator | addon_unreachable | no_answer | — | Syndra can't reach {system}'s add-on. Check that its container is running. Syndra keeps trying to reach it. |
| operator | addon_unreachable | wrong_host | — | Something answered at {system}'s add-on address, but it isn't the add-on registered here. Check the address and the shared secret, then restart the add-on. |
| operator | addon_unreachable | timeout | — | {system}'s add-on started answering and stopped. Syndra keeps trying to reach it. If it lasts, read the add-on's log. |
| operator | addon_unreachable | fault | — | {system}'s add-on answered with an error it didn't explain. Read the add-on's log. |
| operator | addon_unreachable | no_key | — | Syndra can't load {system}'s shared secret. Check Syndra's secret file. |
| operator | addon_unreachable | no_answer | {n} | Syndra can't reach {system}'s add-on. Check that its container is running. Syndra keeps trying to reach it. Syndra tries again in {n} s. |
| operator | app_unreachable | — | — | {system}'s add-on is running but can't reach {product}. Check that {product} is on. |
| operator | app_unreachable | unusable | — | {product} didn't give its add-on an answer it could use. Check {product}, then read again. |
| operator | read_refused | — | — | {system}'s add-on didn't take this. Read the add-on's log. |
| operator | read_refused | not_configured | — | Syndra's configuration names no add-on for {system}. Check Syndra's add-on configuration. |
| operator | addon_outdated | — | — | {system}'s add-on doesn't offer this. Update the add-on. |
| operator | addon_outdated | functions named | — | {product} answers differently from what {system}'s add-on expects. Update the add-on. |
| operator | addon_outdated | unchecked | — | {product} changed how it answers this, so Syndra won't use it. Update the add-on. |
| operator | cooldown | — | {n} | {system} was read moments ago. Read it again in {n} s. |
| operator | busy | — | {n} | {product} is busy right now. Try again in {n} s. |
| member read | addon_unreachable, app_unreachable | — | — | {system} can't be read right now. Nothing for you to do. |
| member read | read_refused, addon_outdated | — | — | {system} can't be read right now. Ask makerspace staff. |
| member read | addon_outdated | unchecked | — | {system} can't be read right now. Ask makerspace staff. |
| member read | busy | — | {n} | {system} is busy right now. Try again in {n} s. |
| member write | addon_unreachable, app_unreachable | — | — | Nothing went out. {system} isn't answering right now. Try again when {system} answers. |
| member write | read_refused, addon_outdated | — | — | Nothing went out. {system} can't do this right now. Ask makerspace staff. |
| member write | addon_outdated | functions named | — | Nothing went out. {system} was updated and makerspace staff need to update Syndra first. Ask makerspace staff. |
| member write | busy | — | {n} | Nothing went out. {system} is busy right now. Try again in {n} s. |

`busy` (added 22 Nov 2026 from the 8g staging run; a busy add-on queue or busy app is not an outage) is the add-on's `TARGET_BUSY`, or a kept copy it served as `busy`: nothing was sent, nothing is down, and the wait is the add-on's `Retry-After`. An operator's `app_unreachable` and `read_refused` say the add-on's own sentence instead, when it gave one. An operator's write where nothing went out is "Nothing went out." before the sentence above, and "Try again when {system} answers." after it for either outage. `not_configured` (added 23 Nov 2026) is Syndra refusing before it sent anything because no configuration names an add-on for the system; it is `read_refused`'s only cause, and Syndra's own words are never put in `detail`. `unusable` is the add-on's `NO_CURRENT_READ` or `TARGET_UNREADABLE` with no words of its own; it reaches the page only inside a 503's message.

| Where | Says |
|---|---|
| A write sent whose answer was lost (202 `unconfirmed`): the word, then the line, then the step | Not confirmed yet · This may have been applied. · Syndra is checking; don't send it again. |
| A write where nothing went out (503 `NOTHING_SENT`): the word | Not sent |
| A revocation, on its reply: the word, then the backend's sentence | Recorded · Recorded. Not yet applied on {system}. Until it is, the account there still works. Syndra applies it by itself when {system} answers. |
| A revocation, on its reply, while Syndra's checks hold {system} down (design §13.4) | Recorded. Not yet applied on {system}: {§13.1's sentence} Until it is applied, the account there still works. Syndra applies it by itself when {system} answers. |
| A revocation, on its reply, while {system}'s version report is `changed` (the row is not sent yet, so it names no function and says "may"; PR 282 fix round 3) | Recorded. Not yet applied on {system}. {system} changed functions Syndra uses, so this may wait until its add-on is updated. Until it is applied, the account there still works. Syndra applies it by itself as soon as it can; if it waits, update the add-on. |
| A revocation, on its reply, while {system}'s add-on stopped a function for everyone (its version report halts on a function's own record, design-version-check §12.2; Syndra cannot know before sending which functions a removal uses, §14, so "may"; `propagation.RemovalNeeds`, the held row's own reading) | Recorded. Not yet applied on {system}; it may wait on its add-on. If it does, press Try again on {system}'s page. Until it is applied, the account there still works. (Owner, 28 Dec 2026.) |
| A revocation, on its reply, while a function is stopped for everyone and the report changed (both) | Recorded. Not yet applied on {system}; it may wait on its add-on. If it does, update the add-on, then press Try again on {system}'s page. Until it is applied, the account there still works. (Owner, 28 Dec 2026.) |
| A revocation, on its reply, while a narrowed record names the person removed (certain: their row ends blocked until Try again, design-version-check §12.4) | Recorded. Not yet applied on {system}: its add-on stopped a function this needs, so this waits until Try again on {system}'s page works. Until it is applied, the account there still works. (Owner, 28 Dec 2026.) |
| A revocation, on its reply, while a narrowed record names the person removed and the report changed | Recorded. Not yet applied on {system}: its add-on stopped a function this needs. Update the add-on, then press Try again on {system}'s page. Until then, the account there still works. (Owner, 28 Dec 2026.) |
| Any of the four above, with the background drain off | The same, then: It waits in Pending changes until you press Send. |
| A revocation, on its reply, the background drain off (either sentence above, with this ending) | … Until it is, the account there still works. (Held down by Syndra's checks, or its add-on may hold it: Until it is applied, the account there still works.) It waits in Pending changes until you press Send. |
| A revocation, on its reply: the step once the credential is replaced | Nothing for you to do. (Drain off: Press Send on Pending changes. Version report `changed`: Update the add-on; Syndra then applies it by itself. Changed and drain off: Update the add-on, then press Send on Pending changes. Not known yet whether the drain is on: Open Pending changes to see what has not reached {system} yet. Changed: Update the add-on. While a function is stopped for everyone or for this person, the reply's own sentence carries the step (Try again, after the update when a function also changed), so none is added; one narrowed to someone else changes nothing here. Owner, 28 Dec 2026.) |
| The credential half of a revocation that may have landed | The credential may have been replaced. Syndra is checking; don't send it again. |
| Unfinished revocations, a row still on its way to a connected system | Recorded {date}. Not yet applied on {system}; until it is, the account there still works. Syndra applies it by itself when {system} answers. |
| The same, while Syndra's checks hold {system} down (design §13.4) | Recorded {date}. Not yet applied on {system}: {§13.1's sentence} Until it is applied, the account there still works. Syndra applies it by itself once {system} answers. |
| The same, a row the add-on held for its version check (`held_by`): the background drain on | Recorded {date}. Not yet applied on {system}: it waits for an add-on update. Until it is, the account there still works. Syndra applies it by itself once the add-on is updated. |
| The same: the drain off | Recorded {date}. Not yet applied on {system}: it waits for an add-on update. Until it is, the account there still works. Press Send on Pending changes once the add-on is updated. |
| The same: not known yet whether the drain is on (no promise) | Recorded {date}. Not yet applied on {system}: it waits for an add-on update. Until it is, the account there still works. Once the add-on is updated, open Pending changes to see what still waits. |
| The same, for Zitadel | Recorded {date}. Not yet applied in Zitadel; until it is, they keep the role there. Syndra applies it by itself. |
| Audit, a revocation that reached a connected system | A revocation reached {system}: it is in force there now |
| Audit, a revocation that reached Zitadel | A revocation reached Zitadel: the role no longer signs them in |
| A send halted because {system} has been busy for over half an hour (backend `busyHaltAfter`), the word on the target page | {system} has been busy since {time} |
| The same: the step, background drain on (`sendsNext`, `drain-outcome.ts`) | Once {system} is free, revocations go on their own; send the rest again. |
| The same: the step, background drain off (`REVOCATION_DRAIN_ENABLED=false`), or a change held for you | Once {system} is free, press Send on Pending changes to try again. |
| The same, a row's reason (backend `busyHaltWhy`) | {system} has been busy since {time}; nothing was sent. {the step: "Syndra sends it again by itself." when the drain runs and claims it, else the one above} |

The busy step names the system or says nothing of it: with no name it is the step alone ("Press Send on Pending changes to try again."), never "once it answers". Busy is not down, so it never says "isn't answering".
| Home, a system not checked because its add-on did not answer | Its add-on did not answer when Syndra last tried. Check that the add-on is running. |
| Home, a system not checked because its app did not | Its add-on answered and could not reach the system behind it. Check that the system is on. |
| Home, a system not checked because of the version hold (`addon_held`) | It changed functions Syndra uses, so Syndra can't check it. Update the add-on. (Where the system is named, its name replaces It.) |
| Check now, a pass stopped on the version hold or an old add-on (`addon_held`, `addon_outdated`): after the check's first line and the reason's own sentence | Then check again. (The reason's own sentence already says to update the add-on.) Never "try again once it is reachable": waiting does not end it. |

`unchecked` (added 28 Dec 2026, slice 9h) is a read the add-on made through a function its app changed: shown, never acted on or counted (design-version-check §6.1). On the wire it is `addon_outdated` with the cause `unchecked`, so every rule for an outdated add-on (no wait of Syndra's own, a member asked to ask staff) holds for it. `functions named` is `addon_outdated` whose detail names the functions the add-on is behind on (`TARGET_VERSION_UNSUPPORTED`'s `details.functions`); Its sentence names no function: Syndra's sentences can reach Basic, and function names appear only in Advanced's list (owner, Q6, 27 Dec 2026).

### When a system changed under its add-on (addon-contract slice 9h, design-version-check §9)

`{product}` TrueNAS, `{version}` the short version ("26.04.0"), `{system}` the system's name, `{m}` functions changed or missing, `{t}` functions checked, `{k}` people from `waiting_removals`, `{n}` a count. Function names are `{product}`'s own words: shown in mono, in Advanced's row and its dialog and in the add-on's own sentences shown as written, never in a sentence Syndra writes for Basic, never to a member. `{age}` is the read strip's own age. `versionCheckCopyGuide.test.ts` holds the notice, the row, its button, the dialog, the list and the outcome to these rows; the hold decides per change (design-version-check §14), so a change that needs no changed function is sent.

| Where | Says |
|---|---|
| The system page, the version check `unchanged` | Nothing. No notice, no word and no dot, on any version. In Advanced, the row Functions Syndra uses with its count, {t}, and its button; no word and no dot beside them. |
| The notice, nobody waiting: title | {product} {version} changed {m} functions Syndra uses. (One: {product} {version} changed a function Syndra uses.) |
| The same: body | Changes that need them wait unsent. Everything else works. (One: Changes that need it wait unsent.) |
| "Everything else works.", its condition | Said only when the report names at least one changed or missing function ({m} > 0): the hold is per change, so with none named there is nothing to say it of. Never said while anything stands stopped (slice 9j): then not everything else works. |
| {m}, while a function is also stopped (slice 9j) | Counts only the functions changed or missing that nothing stopped. One both changed and stopped is said by the stopped notice alone, one notice per function (owner, 28 Dec 2026); with no other, this notice is not drawn and the stopped notice says the people. |
| The same: next | Update the add-on. What waited is then sent, or waits for you in Pending changes. |
| The notice, revocations waiting: title | {k} people whose access was revoked still have it on {system}. (One: 1 person whose access was revoked still has it on {system}.) |
| The same: body | {product} {version} changed {m} functions Syndra uses, so their revocations wait unsent. They are listed under Unfinished revocations. Everything else works. (One person: so that revocation waits unsent. It is listed under Unfinished revocations.) |
| The same: body, when the add-on did not answer this read | Their revocations wait unsent until {system}'s add-on is updated. They are listed under Unfinished revocations. (One person: That revocation waits unsent until {system}'s add-on is updated. It is listed under Unfinished revocations.) |
| The same: next, the background drain on | Update the add-on. Syndra then sends their revocations by itself. |
| The same: next, the drain off | Update the add-on, then press Send on Pending changes. |
| The same: next, not known yet whether the drain is on | Update the add-on. |
| The notice's control | **Read again**; **Reading** while it runs (section 13's words). |
| Beside it, while it runs | Reading {system} now. |
| Beside it, still held | Read just now: {product} still answers them differently. Update the add-on, then read again. (One: still answers it differently.) |
| Beside it, refused or failed | Section 13's rows, unchanged: the cooldown line, or **Not read** and the failure's own sentence. |
| The seat, after Read again found nothing held: word, sentence, step | Checked fine · {product} {version} answers every function Syndra uses the way its add-on expects. · Syndra sends what waited on its own, except any change that waits for you in Pending changes. |
| The same: step, the drain off | What waited is in Pending changes: press Send to send it. |
| The same: step, not known yet whether the drain is on, or while a stopped record stands (slice 9j: what waited may still wait on it, so nothing is promised) | What waited is in Pending changes. Open it to see what still waits. |
| After Read again, the check still held only by functions both changed and stopped (slice 9j's notice says them) | Nothing: 9h's notice closes with no answer, and focus goes to 9j's Try again, whose notice says what to do. (Owner, 28 Dec 2026.) |
| The reach card, `unread`: label, then sentence | Still checking {product} · Syndra's add-on hasn't finished checking {product} yet. Changes wait, and it checks again by itself. Nothing for you to do. |
| The same, once the send has halted (30 minutes): label, then sentence | Syndra's add-on can't check {product} · It has been trying since {time}, and no change was sent. Read the add-on's log. |
| The reach card's own sentence while held or `unread` | Nothing: the word, the pips and the faint line only. Never "Accepting changes." |
| The functions row: label; seat at rest, held, `unread` | Functions Syndra uses · {t} · {m} of {t} changed · Not checked yet |
| The functions row's button, the same words in every state | **Show the list** |
| The dialog: title | Functions Syndra uses |
| The dialog: lede, nothing held | {product} {version} answers every function Syndra uses the way its add-on expects. Nothing for you to do. |
| The dialog: lede, held | {product} {version} changed {m} functions Syndra uses. Update the add-on. (One: {product} {version} changed a function Syndra uses. Update the add-on.) |
| The dialog: lede, held, revocations waiting | {k} people whose access was revoked still have it on {system}. Then the held lede, unchanged. (One: 1 person whose access was revoked still has it on {system}.) |
| The dialog: its note | Checked {when}. Then the page's read strip, word for word: {system} was read {age}. ({when} is the moment the add-on compared, in the configured zone, said as the 9j board says every time in this dialog (`formatClockOn`): "14:05 on 23 Dec", today too. With no `checked_at`, the read strip's sentence alone.) |
| The dialog: its control | **Close** |
| The list, per function: the kind | Read · Write |
| The list, per function: the verdict | Checked fine · Changed, then the add-on's `detail` as written, in mono · Missing, then: {product} no longer lists it for Syndra's key. |
| The list, a changed function that holds work | Held because of it: {the operations' labels as What it can do says them, A to Z}. |
| The list, a changed or missing function that waiting changes need: its own line, last | {n} changes wait on it. Never drawn for none. (One: 1 change waits on it.) |
| The list's caption | The add-on compares these with the {product} it was built for, every time it connects. |
| A read marked `unchecked`, to an operator (the read strip; no control) | {product} changed how it answers this. Syndra shows it but doesn't act on it or count it. Update the add-on. |
| The same, to a member | {system} was updated, so this may be incomplete. Nothing for you to do. |
| The send summary, rows held for the hold: the detail | {system} is waiting for an add-on update, so {n} changes were not sent. (One: so one change was not sent.) |
| The same: the step, the drain on (held rows send themselves at their next try, `not_before`; one sentence after every held and unanswered line of the send) | Syndra sends them again on its own, except any change that waits for you; each change below says which. (One: Syndra sends it again on its own, unless it waits for you; the change below says whether.) |
| The same: the outcome's next step when rows were held, the drain on | Update the add-on. What waited is then sent, or waits for you in Pending changes. |
| The same: the step, the drain off, or a change held for you | Once the add-on is updated, press Send on Pending changes to try again. |
| Pending changes, a row the add-on held (`held_by`), beside its own wait reason, never over it | Waits for {system}'s add-on to be updated |

### When a function stopped after it misbehaved (addon-contract slice 9j, design-version-check §12)

Settled 28 Dec 2026, by the owner, from the 9j board (`design_handoff_syndra/version-check-9j/design/version-check-9j-prototype.html`, its `?lay=copy` view): option A, the notice acts. The reason, the step and **Try again** sit in the one Notice. The question opens on its own line under the button, and the answer lands beside it. Once no record stands, the seat shows the outcome as 9h's block above does after Read again: both answers are one form, with no box (the dot and its light, the words at the card's inset). People read that a function is **stopped**, never "held" or "on hold": "On hold" is a person's access with a review date. Syndra's own sentences name no function. A function's name shows only in the add-on's reason, shown as written in mono, and in Advanced's list. The one-account lines say only what was seen, never that the function works for anyone else. `{account}` is a person's name, never an id. `{when}` is `observed[].seen_at` in the configured zone, said the board's way and one way across the whole dialog, its note included (`formatClockOn`, owner 28 Dec 2026): "08:35 on 27 Dec", today too; " UTC" once, at its end, while the server's zone is unknown. `{n}` is a count of accounts, `{m}` of functions stopped, `{t}` of functions checked. Each "after Try again" row is a word, then a sentence, then a step, separated by ·, and its row is chosen by the backend's `ending` (design-version-check §12.5's table): every ending is a 200, and the only refusals are 422 `CONFIRMATION_REQUIRED` and 409 `RETRY_REFUSED`. The board's "Withdrawn access" in the second body is "Unfinished revocations" here, the page's name in `nav.ts` and the name 9h's body already uses.

| Where | Says |
|---|---|
| The notice, a function stopped: title | {product} accepted a change twice and didn't make it. |
| The same: body | Syndra has stopped using that function, so it can't repeat this. Changes that need it wait unsent. |
| The same: next | Check {account}'s account in {product}, then press Try again. |
| The notice, a function stopped and revocations waiting: title (9h's line, unchanged) | {k} people whose access was revoked still have it on {system}. |
| The same: body | {product} accepted a change twice and didn't make it. Syndra has stopped using that function so it can't repeat this, and their revocations wait unsent. They are listed under Unfinished revocations. |
| The notice, one account only: title | {product} isn't making a change for {account}. |
| The same: body | It accepted the change twice and didn't make it. Syndra has stopped sending that change for {account} only. Everyone else's changes go out. |
| The same: next | Check that account in {product}, then press Try again. |
| The notice, several accounts: title | {product} isn't making a change for {n} accounts. |
| The same: body | It accepted each change twice and didn't make it. Syndra has stopped sending those changes for these accounts only. Everyone else's changes go out. |
| The same: next | Check each account in {product}, then press its Try again. |
| Any of these, when a stopped function's shape changed too: next | Update the add-on, then press Try again. (Several records: then press its Try again.) (Owner, 28 Dec 2026.) |
| A function stopped whose shape changed too: the body ends | {product} {version} changed that function too. (Owner, 28 Dec 2026: one notice per function, so 9h's notice does not count it.) |
| The notice, one account or several, revocations waiting: title (9h's line, unchanged), then body | {k} people whose access was revoked still have it on {system}. · The notice's own title and body for the accounts, then: Their revocations are listed under Unfinished revocations. (Owner, 28 Dec 2026: the people lead whatever kind of record stands.) |
| Under it, one line per record: the function's own first, then each account's A to Z | {account}, then the add-on's reason as written, in mono. Never an id. |
| Each record's control | **Try again** |
| The question, a function stopped | Send one change to see if it works now? Syndra sends one waiting change and nothing else. |
| The question, one account | Send {account}'s change to see if it takes now? Syndra sends that one change and nothing else. |
| Its two buttons; the second while it runs | Not now · **Send one change** · Sending |
| Under Send, off while another record's change is sending | Syndra sends one change at a time. This one can go when the other answers. |
| Under Try again, off on a function whose shape changed (the add-on refuses it) | Update the add-on first; then Try again works. |
| After Try again, it took: word, sentence, step | **Works again** · {product} made the change this time. Syndra uses that function again and is sending what waited. · Nothing for you to do. |
| The same, an account's own | **Works again** · {product} made {account}'s change this time. Syndra sends their changes as usual again. · Nothing for you to do. |
| After Try again, it took for another account | **It took for another account** · Syndra is sending what waited. {account}'s account is the one that still doesn't take the change. · Check that account in {product}, then press Try again. |
| After Try again, it didn't | **Still the same** · {product} accepted {account}'s change twice and didn't make it. Nothing else was sent. · Check {product}, or update the add-on. |
| After Try again, nothing was tested (`untested`; and `already` on a function's own record) | **Nothing was tested** · The change Syndra sent didn't touch what failed, so nothing was proved. · Press Try again to send the next one. |
| The same, an account already as Syndra wants it (`already` on a narrowed record: the trial answered `no_change`, so nothing was sent) | **Nothing was tested** · {account} is already as Syndra wants it, so nothing was sent and their changes stay stopped. · When their access next changes, that change stops here. Press Try again then and it is sent. |
| After Try again, another send was running (`unsent`, `why` `drain_in_progress`) | **Nothing was sent** · Another send was running, so nothing was tested. · Press Try again in a moment. (Owner, 28 Dec 2026.) |
| After Try again, that change was settled (`unsent`, `why` `row_settled`) | **Nothing was sent** · That change was settled before it went out. · Nothing for you to do. (Owner, 28 Dec 2026.) |
| After Try again, nothing was sent (busy, unreachable, changed under the read, the read before failed) | **Nothing was sent** · §19's sentence for why, then: so nothing was tested. · Press Try again when {system} answers. |
| After Try again, no change could be made (no accepted manifest) | **Nothing was sent** · §19's sentence for why, then: Nothing was tested. · Press Try again once {system} answers. |
| After Try again, any other ending (refused, a stale plan, in doubt, not confirmed) | **Not confirmed** · Syndra sent one change and couldn't confirm it took, so nothing was proved and that function is still stopped. · Press Try again. |
| The same, an account's own | **Not confirmed** · Syndra sent {account}'s change and couldn't confirm it took, so nothing was proved and their changes stay stopped. · Press Try again. |
| After Try again, TrueNAS changed version (`unproved` with `version_changed`; either record) | **Not confirmed** · Syndra couldn't confirm the change took, and {product} changed version meanwhile. · Where things stand now is shown on this page. |
| Try again refused (409 `RETRY_REFUSED`), the read after it shows another record or another time in the pressed one's place, above the records | **Nothing was sent** · Something changed on {system} after this page loaded; it's shown below as it is now. |
| Try again refused, nothing is stopped any more (the read after it), in the seat | **Nothing is stopped now** · Nothing for you to do. |
| The same words, in the seat, when a later read empties the records under an answer said beside or above them (it takes focus, as the button it was on went with them) | **Nothing is stopped now** · Nothing for you to do. |
| Try again refused, the read after it shows the pressed record as it was (the add-on refused), above the records | **Nothing was sent** · The add-on has nothing stopped for this account. · Nothing for you to do. (A function's own record: for this function.) |
| Try again refused, the read after it did not answer (or failed, leaving the read from before the press), above the records | **Nothing was sent** · Something changed on {system} after this page loaded, and it isn't answering right now. · This page updates when it does. |
| Try again not done otherwise, beside the record: as every write says the error (`outcomeFromError`, with its countdown, its detail and the reference to quote under it) | **Nothing was sent** · the error's sentence · its step. A write that may have gone through (a lost reply, a fault after the send): **Not confirmed**, since the one change may have gone. Syndra's own fault before the send (500 `RETRY_FAILED`) and 503 `NOTHING_SENT` sent nothing. The system cannot do it now (409 `OPERATION_UNAVAILABLE`): That system cannot do this right now. · Try again in a minute. If it keeps failing, ask makerspace staff. |
| After Try again, another check was running (`unsent`, `why` `check_in_progress`: Try again's read waited for the monitor's own check and its wait ran out) | **Nothing was sent** · Another check was running, so nothing was tested. · Press Try again in a moment. (Owner, 28 Dec 2026: the drain_in_progress row's shape, "check" for "send".) |
| The list, a stopped function: verdict, then each record | Stopped · {account}'s account, {when}, then the add-on's reason as written, in mono |
| The list, a function both stopped and changed: verdict | Stopped, changed · Stopped, missing |
| The list, a function stopped for an account only | Checked fine · Not for {account}, since {when}, then the add-on's reason as written, in mono |
| The list, a stopped function that holds work (the board's "Held because of it", in this section's word) | Stopped because of it: {the operations' labels as What it can do says them, A to Z}. |
| The list, a stopped function that waiting changes need: its own line, last | {n} changes wait on it. Never drawn for none. (One: 1 change waits on it.) |
| The functions row: seat, in this order | {m} of {t} stopped · with a changed function too: {m} of {t} off · a changed function beside accounts only: {m} of {t} changed · accounts only: Not for {n} accounts (one: Not for 1 account) |
| Home, the block's title (9j.4b) | Systems that didn't do what Syndra asked. (Owner, 28 Dec 2026; Basic and Advanced.) |
| Home, its row (design-version-check §12.5) | {product} didn't do what Syndra asked on {system}. {k} people who left still have access. One: 1 person who left still has access. None: the first sentence alone. No product known: {system} didn't do what Syndra asked. Then **Open {system}**. |
| Audit, `addon.function_held` / `addon.function_cleared` | {system}'s add-on stopped {function} after a change didn't take · {system}'s add-on uses {function} again. Narrowed, the account follows the function: {system}'s add-on stopped {function} for {account} after a change didn't take · {system}'s add-on uses {function} for {account} again. The system by its configured name, the account by the person's name, never an id. A person's own Activity says the line without them. (Owner, 28 Dec 2026.) |
