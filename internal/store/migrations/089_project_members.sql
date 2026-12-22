-- Shared projects (#1364): who else may open a project, and whether they
-- may also chat in it. The project's own person isn't listed.
CREATE TABLE project_members (
  project_id TEXT NOT NULL,
  person_id  TEXT NOT NULL,
  access     TEXT NOT NULL CHECK (access IN ('view', 'chat')),
  created_at TEXT NOT NULL,
  PRIMARY KEY (project_id, person_id)
);
CREATE INDEX project_members_person ON project_members(person_id);
