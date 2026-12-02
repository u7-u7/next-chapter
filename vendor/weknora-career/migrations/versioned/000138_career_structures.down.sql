DROP TRIGGER IF EXISTS career_structure_basis_no_update ON career_structure_sets;
DROP FUNCTION IF EXISTS career_structure_basis_immutable();
DROP TRIGGER IF EXISTS career_structure_snapshot_no_update ON career_structure_snapshots;
DROP FUNCTION IF EXISTS career_structure_snapshot_immutable();
DROP TRIGGER IF EXISTS career_structure_receipt_tombstone_before_delete ON career_structure_sets;
DROP FUNCTION IF EXISTS career_structure_receipt_tombstone();
DROP TABLE IF EXISTS career_structure_receipts;
DROP TABLE IF EXISTS career_structure_snapshots;
DROP TABLE IF EXISTS career_structure_sets;
