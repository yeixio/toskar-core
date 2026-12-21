-- Animal alerts (#1508): the animals an automation's camera is watched for,
-- and the picture a run's result is about.
ALTER TABLE automations ADD COLUMN alert_json TEXT;
ALTER TABLE automation_runs ADD COLUMN picture_id TEXT;
-- Automations made with Answer the door, or by describing one a device
-- starts, had an hourly schedule nobody asked for, which also ran them
-- every hour. The form has no schedule for these, so it goes.
UPDATE automations
SET schedule_json = json_object('kind', 'manual', 'time_zone', time_zone), next_run_at = NULL
WHERE trigger_json LIKE '%"kind":"device"%'
	AND json_extract(schedule_json, '$.kind') = 'interval'
	AND json_extract(schedule_json, '$.every_seconds') = 3600;
