-- 000104_outbox_held_by (addon-contract 9h-a; design-version-check §14,
-- decided by the owner 28 Dec 2026, Q14 yes)
--
-- The app functions the add-on last named when it held this row for its
-- version check (TARGET_VERSION_UNSUPPORTED details.functions): written by the
-- one path for a send where nothing went out (DeferPropagation), emptied by
-- every other return to pending. Non-empty is the version hold's wait reason;
-- the target page counts the unresolved rows per function from it. A 000103
-- backend still running beside it never writes it and reads nothing from it.
ALTER TABLE propagation_outbox ADD COLUMN IF NOT EXISTS held_by TEXT[] NOT NULL DEFAULT '{}';
