package db

import (
	"context"
	"encoding/json"
	"fmt"
)

// FunctionHold is one record an add-on keeps of a function it stopped after
// it misbehaved in use (design-version-check §12.3), as health's
// observed[] carries it. Function, Subject and SeenAt are the hold: a record
// rewritten after a second trial gets a new SeenAt, so it is a new hold.
type FunctionHold struct {
	Function string `json:"function"`
	Subject  string `json:"subject"`
	SeenAt   string `json:"seen_at"`
	Detail   string `json:"detail"`
	Narrowed bool   `json:"narrowed"`
}

// The two events, audited by the system with the target as the resource and
// the record's subject as the person (design-version-check §12.2).
const (
	AuditFunctionHeld    = "addon.function_held"
	AuditFunctionCleared = "addon.function_cleared"
)

// RecordFunctionHolds tells a target's stopped functions once per hold
// (design-version-check §12.2): addon.function_held for every record in holds
// with no held event yet, and addon.function_cleared for every held event with
// no cleared one whose record holds no longer lists. holds is the target's
// whole current report: the caller never passes an unread one, since a record
// missing from it would read as cleared.
//
// audit_logs is the store, so once holds across a restart with nothing else
// kept. The key is in the row: resource_id the target, target_zitadel_user_id
// the subject, details' function and seen_at.
// ponytail: NOT EXISTS, not a unique index: the monitor's probe is this
// target's only caller, one at a time. Add a partial unique index if a second
// writer ever appears.
func RecordFunctionHolds(ctx context.Context, target, version string, holds []FunctionHold) error {
	if holds == nil {
		holds = []FunctionHold{}
	}
	raw, err := json.Marshal(holds)
	if err != nil {
		return fmt.Errorf("function holds for %s: %w", target, err)
	}
	const sameHold = `a.resource_id = $1::text AND a.target_zitadel_user_id = h.subject
		AND a.details->>'function' = h.function AND a.details->>'seen_at' = h.seen_at`
	const held = `
		INSERT INTO audit_logs (actor_zitadel_user_id, target_zitadel_user_id, action, resource_id, details)
		SELECT 'system', h.subject, '` + AuditFunctionHeld + `', $1::text, jsonb_build_object(
			'system', $1::text, 'function', h.function, 'subject', h.subject, 'narrowed', h.narrowed,
			'seen_at', h.seen_at, 'version', $2::text, 'reason', h.detail)
		  FROM jsonb_to_recordset($3::jsonb) AS h(function text, subject text, seen_at text, detail text, narrowed boolean)
		 WHERE NOT EXISTS (SELECT 1 FROM audit_logs a WHERE a.action = '` + AuditFunctionHeld + `' AND ` + sameHold + `)`
	const cleared = `
		INSERT INTO audit_logs (actor_zitadel_user_id, target_zitadel_user_id, action, resource_id, details)
		SELECT 'system', h.subject, '` + AuditFunctionCleared + `', $1::text, h.details || jsonb_build_object('version', $2::text)
		  FROM (SELECT a.target_zitadel_user_id AS subject, a.details->>'function' AS function,
		               a.details->>'seen_at' AS seen_at, a.details
		          FROM audit_logs a WHERE a.action = '` + AuditFunctionHeld + `' AND a.resource_id = $1::text) h
		 WHERE NOT EXISTS (SELECT 1 FROM audit_logs a WHERE a.action = '` + AuditFunctionCleared + `' AND ` + sameHold + `)
		   AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset($3::jsonb) AS n(function text, subject text, seen_at text)
		                    WHERE n.function = h.function AND n.subject = h.subject AND n.seen_at = h.seen_at)`
	// Cleared first: a held event written in this call is never cleared by it.
	for _, q := range []string{cleared, held} {
		if _, err := querier(ctx).Exec(ctx, q, target, version, raw); err != nil {
			return fmt.Errorf("function holds for %s: %w", target, err)
		}
	}
	return nil
}
