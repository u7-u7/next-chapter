LOCK TABLE career_applications,career_application_items,career_application_events,career_application_receipts IN ACCESS EXCLUSIVE MODE;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM career_applications) OR EXISTS(SELECT 1 FROM career_application_items) OR EXISTS(SELECT 1 FROM career_application_events) OR EXISTS(SELECT 1 FROM career_application_receipts) THEN
 RAISE EXCEPTION 'refuse to discard applications or replay tombstones'; END IF;
END $$;
DROP TABLE career_application_receipts;
DROP TABLE career_application_events;
DROP TABLE career_application_items;
DROP TABLE career_applications;
DROP FUNCTION career_application_tombstone();
DROP FUNCTION career_application_guard();
DROP FUNCTION career_application_event_immutable();
