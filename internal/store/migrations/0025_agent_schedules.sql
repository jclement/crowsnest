-- 0025: schedules agents make (DESIGN.md 7.8, agent schedules), and one-off schedules.
--
-- created_by and updated_by say who made and last changed a schedule: '' the human (the app),
-- 'orchestrator', or 'lead:<slug>' for a project's lead. An agent may change or remove only the
-- schedules it made (created_by is its own name); the human may change any.
--
-- approval is '' for a schedule the human made (it never needs one), else 'pending' (new or
-- edited by an agent: it does not run), 'approved' or 'denied'. question_id is the open
-- question that asks the human (q_<n>), '' when none is open.
--
-- at is a one-off's local date and time ('YYYY-MM-DD HH:MM', every = 'once'), else ''.
ALTER TABLE schedules ADD COLUMN created_by  TEXT NOT NULL DEFAULT '';
ALTER TABLE schedules ADD COLUMN updated_by  TEXT NOT NULL DEFAULT '';
ALTER TABLE schedules ADD COLUMN approval    TEXT NOT NULL DEFAULT '';
ALTER TABLE schedules ADD COLUMN question_id TEXT NOT NULL DEFAULT '';
ALTER TABLE schedules ADD COLUMN at          TEXT NOT NULL DEFAULT '';
