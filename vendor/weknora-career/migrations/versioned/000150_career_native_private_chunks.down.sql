-- Run transactionally like the other Career migrations. Never erase live index rows.
LOCK TABLE career_private.source_chunks IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_private.source_chunks) THEN
  RAISE EXCEPTION 'refuse to erase nonempty private source index';
 END IF;
END $$;
DROP TABLE career_private.source_chunks;
-- RESTRICT is intentional: unrelated namespace objects cause full rollback.
DROP SCHEMA career_private RESTRICT;
