LOCK TABLE career_native_source_policies,career_native_source_bindings,career_native_policy_receipts,career_native_purge_intents IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_native_source_policies) OR EXISTS(SELECT 1 FROM career_native_source_bindings) OR EXISTS(SELECT 1 FROM career_native_policy_receipts) OR EXISTS(SELECT 1 FROM career_native_purge_intents) THEN RAISE EXCEPTION 'refuse to erase private authority/history/purge state'; END IF;
END $$;
DROP TABLE career_native_purge_intents;
DROP TABLE career_native_policy_receipts;
DROP TABLE career_native_source_bindings;
DROP FUNCTION career_native_binding_tombstone();
DROP FUNCTION career_native_binding_guard();
DROP TABLE career_native_source_policies;
DROP FUNCTION career_native_policy_guard();
