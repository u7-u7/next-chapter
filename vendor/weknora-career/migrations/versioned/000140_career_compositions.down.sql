DROP TRIGGER IF EXISTS career_composition_basis_no_update ON career_compositions;
DROP FUNCTION IF EXISTS career_composition_basis_immutable();
DROP TRIGGER IF EXISTS career_composition_snapshot_no_update ON career_composition_snapshots;
DROP FUNCTION IF EXISTS career_composition_snapshot_immutable();
DROP TRIGGER IF EXISTS career_composition_receipt_tombstone_before_delete ON career_compositions;
DROP FUNCTION IF EXISTS career_composition_receipt_tombstone();
DROP TABLE IF EXISTS career_composition_receipts;
DROP TABLE IF EXISTS career_composition_snapshots;
DROP TABLE IF EXISTS career_compositions;
