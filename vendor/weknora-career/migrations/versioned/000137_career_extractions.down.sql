DROP TRIGGER IF EXISTS career_extraction_receipt_tombstone_before_delete ON career_extraction_runs;
DROP FUNCTION IF EXISTS career_extraction_receipt_tombstone();
DROP TABLE IF EXISTS career_extraction_receipts;
DROP TABLE IF EXISTS career_extraction_outputs;
DROP TABLE IF EXISTS career_extraction_runs;
