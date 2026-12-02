CREATE INDEX career_answers_sending_deadline
ON career_answers (deadline_at, id) WHERE status = 'sending';
