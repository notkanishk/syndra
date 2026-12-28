package addons

import (
	"os"
	"time"

	"syndra/internal/db"
)

// Injectable dependencies. Mirrors the save-swap-restore pattern used across
// the backend (services/deps.go, cache/deps.go, zitadel/deps.go). Tests drive
// registration and manifest resolution without a live add-on by swapping these.
var (
	getenv             = os.Getenv
	timeNow            = time.Now
	fetchAddonManifest = httpFetchManifest

	// refreshTimeout bounds ONE add-on's manifest read. Per target, never per
	// pass: a shared budget means the first unreachable add-on spends it and
	// every target behind it is cancelled before it is even asked, so one
	// switched-off NAS would suppress the contract check on every other target.
	refreshTimeout = 5 * time.Second

	// callTimeout bounds ONE dispatched operation. Distinct from refreshTimeout
	// because the two have different costs of being wrong: a manifest read that
	// gives up early is retried on the next tick, while an operation that gives
	// up early becomes indeterminate and needs a human.
	callTimeout = 30 * time.Second

	// dialTimeout and tlsHandshakeTimeout bound the two steps before a request
	// is written (design §13.5): a dead address is known in 3 s, not 30.
	// tlsHandshakeTimeout is read when an add-on's client is built
	// (newAddonClient); dialTimeout on every dial (addonDial).
	dialTimeout         = 3 * time.Second
	tlsHandshakeTimeout = 5 * time.Second

	// probeInterval and probeTimeout are the health monitor's (design §13.2):
	// GET /health every 30 s, 5 s each, targets in parallel.
	probeInterval = 30 * time.Second
	probeTimeout  = 5 * time.Second
	// releaseTimeout bounds the one UPDATE a changed version report makes
	// (probe, releaseVersionHolds), apart from the probe's read.
	releaseTimeout = 10 * time.Second
	// writerSlack is the hand-over between one writer's release and the next
	// writer's take (lockedRead's wait): scheduling, never a read or a write.
	writerSlack = time.Second

	// breakerThreshold is how many consecutive non-deterministic failures open a
	// target's circuit. Five, not one: a single timeout is ordinary, and opening
	// on it would make one slow response look like an outage.
	breakerThreshold = 5
	// breakerCooldown is how long the circuit stays open. Short enough that a
	// restarted add-on is picked up within one drain pass, long enough that a
	// down target is not being asked once per queued row.
	breakerCooldown = 30 * time.Second

	// manifestRetryCooldown bounds the on-demand manifest read a call makes when
	// its target has none. Long enough that a burst of refused calls does not
	// become a stream of capability reads at a target that is still starting;
	// far shorter than the refresh period, because the whole point is not to
	// wait for the next tick.
	manifestRetryCooldown = 30 * time.Second

	// rereadAfterShapeRefusal reads a target's manifest again, in the
	// background, after the add-on refused a request's shape (pipe.go).
	rereadAfterShapeRefusal = func(a *Addon) { go a.rereadManifest() }

	dbClaimAddonOperation        = db.ClaimAddonOperation
	dbBeginAddonOperation        = db.BeginAddonOperation
	dbSettleAddonOperation       = db.SettleAddonOperation
	dbUpsertTarget               = db.UpsertTarget
	dbDisableUnconfiguredTargets = db.DisableUnconfiguredTargets
	dbTargetFieldRoles           = db.TargetFieldRoles
	dbSaveTargetFieldRoles       = db.SaveTargetFieldRoles
	dbStatsDescriptors           = db.StatsDescriptors
	dbSaveStatsDescriptors       = db.SaveStatsDescriptors
	// What an operator named a system (SystemNameOf).
	dbTargetName = db.TargetName

	// releaseVersionHolds makes a target's held changes due now, when its
	// version report changed (probe).
	releaseVersionHolds = db.ReleaseVersionHolds
	// recordFunctionHolds tells a target's stopped functions once per hold,
	// when its version report changed (releaseIfChanged: probe and Recheck).
	recordFunctionHolds = db.RecordFunctionHolds
)
