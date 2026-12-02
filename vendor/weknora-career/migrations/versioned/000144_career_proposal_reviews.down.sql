-- Keep the emptiness check and DDL under the same lock/transaction even when
-- the migration runner does not wrap this file in an explicit transaction.
DO $$ BEGIN
 LOCK TABLE career_proposal_reviews, career_approved_compositions IN ACCESS EXCLUSIVE MODE;
 IF EXISTS(SELECT 1 FROM career_proposal_reviews) OR EXISTS(SELECT 1 FROM career_approved_compositions) THEN
  RAISE EXCEPTION 'refuse to discard private review history';
 END IF;
 DROP TABLE career_approved_compositions;
 DROP TABLE career_proposal_reviews;
 DROP FUNCTION career_proposal_immutable();
END $$;
