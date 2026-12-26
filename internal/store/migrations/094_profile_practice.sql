-- The work a profile helps with that needs more careful answers (#232):
-- medical or legal; empty for anything else.
ALTER TABLE profiles ADD COLUMN practice TEXT NOT NULL DEFAULT '';
