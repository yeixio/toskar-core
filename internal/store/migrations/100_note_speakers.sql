-- Who says what in a note's recording. turns is JSON, who speaks when, and
-- '' until that was looked for; speakers is the names the person gave them.
ALTER TABLE notes ADD COLUMN turns TEXT NOT NULL DEFAULT '';
ALTER TABLE notes ADD COLUMN speakers TEXT NOT NULL DEFAULT '[]';
