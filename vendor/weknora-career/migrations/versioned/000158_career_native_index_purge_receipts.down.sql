LOCK TABLE career_native_purge_intents,career_native_index_corpora,career_native_index_publications,career_native_index_purge_receipts IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_native_index_purge_receipts) OR EXISTS(SELECT 1 FROM career_native_purge_intents WHERE state<>'pending' OR attempts>0) THEN
  RAISE EXCEPTION 'retained private purge verification requires explicit migration';
 END IF;
END $$;
DROP TRIGGER career_native_index_rebuilt_receipts ON career_native_index_corpora;
DROP TRIGGER career_native_index_purge_receipt_completed ON career_native_index_purge_receipts;
DROP TRIGGER career_native_index_purge_state_guard ON career_native_purge_intents;
DROP TRIGGER career_native_index_purge_receipt_guard ON career_native_index_purge_receipts;
DROP FUNCTION career_native_index_rebuilt_receipts();
DROP FUNCTION career_native_index_purge_receipt_completed();
DROP FUNCTION career_native_index_purge_state_guard();
DROP FUNCTION career_native_index_purge_receipt_guard();
DROP TABLE career_native_index_purge_receipts;
ALTER TABLE career_native_purge_intents DROP CONSTRAINT career_native_purge_receipt_identity;
ALTER TABLE career_native_purge_intents DROP COLUMN attempts;
ALTER TABLE career_native_purge_intents DROP COLUMN error_code;
ALTER TABLE career_native_purge_intents DROP CONSTRAINT career_native_purge_intents_state_check;
ALTER TABLE career_native_purge_intents ADD CONSTRAINT career_native_purge_intents_state_check CHECK(state='pending');
