-- 000105_function_hold_events_once (addon-contract 9j.4b)
--
-- A stopped function's held and cleared events are told once per hold
-- (design-version-check §12.2): the target, the subject, the function and the
-- record's seen_at are the hold. The database says once, so two writers (a
-- probe and a Recheck) can never write it twice; the writer inserts with
-- ON CONFLICT DO NOTHING (db/function_holds.go). Partial: no other action is
-- touched. Expand-only: a backend rolled back across it starts on the newer
-- schema unchanged, and audit_logs held no such events before this.
CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_logs_function_hold_once
    ON audit_logs (action, resource_id, target_zitadel_user_id, (details->>'function'), (details->>'seen_at'))
    WHERE action IN ('addon.function_held', 'addon.function_cleared');
