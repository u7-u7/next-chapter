LOCK TABLE career_preferences,career_model_request_reservations IN ACCESS EXCLUSIVE MODE;
DO $$
DECLARE table_name TEXT;
BEGIN
 IF EXISTS(SELECT 1 FROM career_preferences) OR EXISTS(SELECT 1 FROM career_model_request_reservations) THEN RAISE EXCEPTION 'private preferences and budget require explicit migration'; END IF;
 FOREACH table_name IN ARRAY ARRAY['career_composition_generations','career_interview_generation_runs','career_roadmap_generations'] LOOP
  IF to_regclass(format('%I.%I',current_schema(),table_name)) IS NOT NULL THEN EXECUTE format('DROP TRIGGER IF EXISTS career_preferences_send_guard ON %I.%I',current_schema(),table_name); END IF;
 END LOOP;
END $$;
DROP FUNCTION career_install_preferences_guards();
DROP FUNCTION career_preferences_send_guard();
DROP TRIGGER career_request_reservation_guard ON career_model_request_reservations;
DROP FUNCTION career_request_reservation_guard();
DROP TABLE career_model_request_reservations;
DROP TRIGGER career_preferences_guard ON career_preferences;
DROP FUNCTION career_preferences_guard();
DROP TABLE career_preferences;
