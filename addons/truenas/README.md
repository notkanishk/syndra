# truenas

The add-on for [TrueNAS SCALE](https://www.truenas.com/truenas-scale/) — SMB
storage accounts, their group membership, and their credentials.

Read [`../README.md`](../README.md) first: it describes the model this
implements, and everything below assumes it.

```bash
go test ./... && go vet ./...
```

## What it maps

| Field (role) | TrueNAS does |
|---|---|
| `group` (membership) | Membership of the named SMB groups, resolved by NAME rather than gid — a mapping binds a role to a group name, and a number compared against a name makes every subject look like drift. A built-in group is never listed and never removed |
| `home` (flag) | A private home folder under the system's one home location (settings) |
| `home_quota` (limit, bytes, `"0"` is no limit) | The user quota on the home folder's dataset; several roles combine by max, and no limit dominates. `/subjects` reports the effective limit TrueNAS holds, when the quota table could be read |
| `enabled` (account) | `locked`, inverted. TrueNAS's word for it is not Syndra's, and the translation belongs here |
| `smb_enabled` (channel) | The account's SMB flag. Off whenever the account is off, whatever the request said. On only together with a password (TrueNAS refuses it otherwise), so it waits for the member's next `password.set` |

The account and its channel are computed by the backend's resolver from whether
the subject holds any mapped role, overridable only by an allowance. A mapping
that named one would fight the derived state on every resolution, so the
backend refuses to accept one.

It speaks contract 2 (`../contract/v2`): `kind: storage`, features
`operations`, `settings`, `storage.reach`, `storage.homes`; a plan of more than
200 subjects is `422 PLAN_TOO_LARGE`; every account it reports carries its
`account_id` (the uid, as a string) and its `standing` (no password yet: waiting
on the member). Its store (`state.db`) writes each binding's `account_id`
beside its `uid` and each recorded call's identity digest beside what contract
1 wrote, so a contract-1 binary rolled back onto it reads it unchanged.
`conformance_test.go` runs the conformance kit (`../conformance`) against it,
over its real transport and a stub NAS behind its dialer: reads only,
`-mutate`, and `-mutate -mutate-settings`, with no MUST failing, each run
with the app hooks and `-require-outage` (CI's addon-conformance job). The
stub is off while a file exists, so the hooks are `touch` and `rm -f`. Against
a real NAS, `-start-app` returns only once the add-on can dial again: it
waits out the 15 s floor between its dial attempts (`reconnectCooldown` in
`nas.go`), or the read after it still finds the NAS unreachable.

Eight operations: `password.set` (the only one a member drives),
`password.rotate`, `account.adopt`, `account.release`, `account.purge`,
`storage.status`, `activity.get`, `health.get`.

## Configuration

| Variable | Notes |
|---|---|
| `TRUENAS_URL` | `wss://host/api/current`. **Must be `wss://`** — TrueNAS revokes a user-linked API key presented over plaintext, so a `ws://` probe destroys the credential |
| `TRUENAS_API_KEY` | Prefer the `_FILE` form. A dedicated local user whose privilege carries `ACCOUNT_WRITE`, `READONLY_ADMIN` and `SYSTEM_AUDIT_READ`. Never `FULL_ADMIN`. The read roles are not decoration — the add-on calls `system.version` at start-up and treats a failure as *unreachable*, so `ACCOUNT_WRITE` alone yields a NAS that reports as down while answering every call perfectly |
| `TRUENAS_SHARE_HOST` | What a **member** types into a file manager. Not the API URL — they are frequently different names, and sending one where the other is meant produces mount instructions that fail for everybody. Unset, the manifest omits the connection block and the member page shows no instructions rather than inventing a host |
| `TRUENAS_SUPPORTED_MAJORS` | The releases this add-on has been recorded against, e.g. `25.04,25.10`. The version gate refuses mutations outside it |
| `TRUENAS_VERIFY_TLS` | Defaults to on. Turning it off hands the API key to whatever answers for the NAS's address |
| `ADDON_TARGET` | This add-on's name in the deployment **and** the HKDF salt. It must equal the backend's `ADDON_TARGETS` entry: a disagreement derives different keys from the same secret, and the symptom is a pin failure indistinguishable from a wrong secret |
| `ADDON_SECRET_FILE` | The one transport secret. Minted by the deployment's own `truenas-addon-secret` service into a volume mounted into both ends |
| `STATS_COLLECT_EVERY` | How often the statistics collector reads the NAS (ISO 8601, default `PT1H`; `0` off). Set `0` for a conformance kit run: its reads move `target_reads` under the freshness checks |
| `TZ` | The zone statistics count days in (`stats_zone` in the manifest); it must be the deployment's one zone, or Syndra will not collect them |

Profile-gated in Compose (`--profile truenas`). The container holds the NAS API
key, so a deployment with no NAS must not be running it.

## Layout

| File | Responsibility |
|---|---|
| `main.go` | Configuration and start-up. Refuses to start without a target URL |
| `server.go` | The six endpoints, and health |
| `transport.go` · `derive.go` | The authenticated channel. Both keys from one secret |
| `capabilities.go` | The manifest — entitlement schema, operation set, per-operation availability |
| `subjects.go` | The state read. The `select` is the security-relevant part |
| `plan.go` · `apply.go` | Rehearse, then converge against a plan id |
| `operations.go` | The one-shot half |
| `storage_status.go` | The member's own view: is my account usable, how much room is left |
| `mutationlog.go` | Append-only, `0600`, hash-chained; written ahead: an intent fsynced before each write, its result after (`mutate` in `apply.go`) |
| `store.go` | bbolt. A result cache and a state mirror — never a queue |
| `stats.go` · `stats_collect.go` · `stats_store.go` | Feature `stats`: the metric descriptors and `GET /stats`; the read-only collector on its own timer; its buffer of days in bbolt |
| `lifecycle.go` | `active` · `draining` · `read_only`, at runtime |
| `username.go` | Deriving the account name. TrueNAS generates none and `user.create` demands one, so it comes from the Zitadel identity's email localpart — the one handle the IdP guarantees stable and unique |

## Two rules with scars behind them

**The `select` on `user.query` names every column, and only these.** TrueNAS
returns `unixhash` and `smbhash` otherwise, and an NT hash is a pass-the-hash
credential — possessing one is equivalent to possessing the password for SMB.
The two hash fields are absent by construction rather than stripped afterwards,
because stripping is a step somebody can forget and the forgetting would not be
visible.

**Never write a decoder against a shape nobody observed.** `activity.get`
decoded `message_timestamp` as a string. It is an integer, so `encoding/json`
failed the *entire* response and the operation answered "the audit log could
not be read" every time it was ever called — for its whole life, with both
suites green, because the recorded fixture stored key names and the names were
right.

Two guards came out of that and both must keep passing:

- `read_shape_test.go` parses this package's own source for the struct behind
  every `nas.call(...)` and asserts each json tag against
  [`../contract/truenas_observed.json`](../contract/truenas_observed.json) — the
  key exists, at the level it is read from, and the Go type can hold what the
  target puts in it. A method decoded here that the recorder never asked about
  fails too: an unrecorded read is a fixture that cannot disagree with anything.
- `truenas_rules_test.go` asserts this add-on's payloads against the target's
  recorded **refusals**. `user.create` refuses a payload with no password
  decision; a hand-written fixture answered that payload with a success, so
  account creation had never worked against any release.

Re-record with `scripts/record-truenas-fixtures.sh` on a major upgrade, and
commit the result. A recording names the release it came from, and a recording
from one major says nothing about another.

## Known state

`TRUENAS_API_KEY`'s permission set **can delete an account** — `ACCOUNT_WRITE`
is what `user.delete` requires, and TrueNAS publishes no narrower role. The
separately injected purge key is therefore an audit and blast-radius separation
— deletion stays out of the long-lived session and every one is traceable to a
credential issued for that single call — and **not** the capability separation
an earlier draft of the design claimed. That draft said the opposite for a
while, which is the worse failure: an unknown invites a check and a plausible
reason ends one.

SMB auditing is per share *and* per group: a share carries `enable`, a
`watch_list` that narrows recording to named groups, and an `ignore_list` that
excludes. `activity.get` reports the shares that were not recording the account
it is answering about; target health answers the separate question of whether
auditing is switched on at all. These are not the same list, and merging them
would send an operator to change a setting they would find already correct.

## Deleting an account by hand

Syndra does not delete TrueNAS accounts yet. "Delete and start over" is
designed (A-27 §6, §7.1) but not built. Until then, an account is deleted on
TrueNAS by whoever holds its admin login, with these steps (TrueNAS 25.10). Do
them for each account.

1. **Check whether Syndra treats the account as its own.** Open the account on
   Syndra's TrueNAS page. If it is listed as one of Syndra's accounts, release
   it there first. Otherwise Syndra reports it as "deleted on TrueNAS" after
   step 3.
2. **Write down two values.** In Credentials › Users, expand the user and note
   its **UID** and **Home Directory**.
3. **Delete the user.** Press Delete, tick **Delete user primary group**, and
   confirm.
4. **Move the home folder aside.** TrueNAS keeps it after the delete, and no
   API moves or removes a folder. Syndra will not make a new home on a folder
   that belongs to someone else. In System › Shell:

   ```sh
   ls -ldn <home path>          # the owner now shows as the old UID
   mkdir -p /mnt/<pool>/_removed
   mv <home path> /mnt/<pool>/_removed/<username>-<yyyy-mm-dd>
   ```

   Put `_removed` outside every share, so members never see it. Delete it once
   you are sure nothing in it is needed. Daily snapshots keep a deleted folder
   recoverable for their retention period.
5. **Remove the old quota (optional).** The quota row stays under the old UID.
   A new account never inherits it, so this is only tidying: Datasets › the
   dataset that holds the homes › User Quotas, then delete the row with the old
   UID.
6. **Check that everything is gone.**
   - The user is gone from Credentials › Users.
   - Its personal group is gone from Credentials › Groups. If it is still there
     and empty, delete it.
   - No share permission names the user. A leftover one shows as a bare number;
     remove it.
7. **Let Syndra make the account again, if it should.** Syndra only creates an
   account for a person in Zitadel whose role reaches TrueNAS. It then queues
   "Gets an account" in Pending changes. Press **Send**: Syndra creates the
   account with a fresh UID from its range, a new home folder, its quota and
   its groups. Read the result back on Syndra's TrueNAS page.

Steps 2 and 6 only read. Steps 3 to 5 change the NAS, and there are no
off-box backups: take them slowly, one account at a time. Syndra never deletes
an account on a timer; deleting is always a staff action.
