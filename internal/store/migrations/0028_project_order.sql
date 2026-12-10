-- 0028: the human's own order of projects (j_217). Every list of projects reads by position.
-- Existing projects take the order they were listed in (by name), so nothing moves until the
-- human reorders; a new project goes to the end.
ALTER TABLE projects ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
UPDATE projects SET position = (
    SELECT COUNT(*) FROM projects AS other
    WHERE other.name COLLATE NOCASE < projects.name COLLATE NOCASE
       OR (other.name COLLATE NOCASE = projects.name COLLATE NOCASE AND other.id <= projects.id)
);
