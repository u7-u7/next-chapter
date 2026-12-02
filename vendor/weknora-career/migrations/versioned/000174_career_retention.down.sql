LOCK TABLE career_retention_policies,career_retention_previews,career_retention_events IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_retention_policies) OR EXISTS(SELECT 1 FROM career_retention_previews) OR EXISTS(SELECT 1 FROM career_retention_events) THEN RAISE EXCEPTION 'private retention policy/authorization history requires explicit migration'; END IF;
END $$;
DROP TRIGGER career_retention_event_guard ON career_retention_events;
DROP FUNCTION career_retention_event_guard();
DROP TABLE career_retention_events;
DROP TRIGGER career_retention_policy_guard ON career_retention_policies;
DROP FUNCTION career_retention_policy_guard();
DROP TRIGGER career_retention_preview_guard ON career_retention_previews;
DROP FUNCTION career_retention_preview_guard();
DROP TABLE career_retention_previews;
DROP TABLE career_retention_policies;
