LOCK TABLE career_roadmap_generations,career_roadmap_generation_receipts IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN IF EXISTS(SELECT 1 FROM career_roadmap_generations) OR EXISTS(SELECT 1 FROM career_roadmap_generation_receipts) THEN RAISE EXCEPTION 'refuse to discard private generation or send-once receipts'; END IF; END $$;
DROP TABLE career_roadmap_generation_receipts;
DROP TABLE career_roadmap_generations;
