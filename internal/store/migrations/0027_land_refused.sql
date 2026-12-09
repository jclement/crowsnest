-- 0027: an allowed land that did not happen (j_147). When the human allows an agent's land
-- request and Land then refuses it (stale or failed evidence, a commit after the request) or
-- fails, the job says so until it is landed or asked for again: "Allowed, but not merged: …".
-- Before this the refusal was only a timeline line, and the answered question looked done.
ALTER TABLE jobs ADD COLUMN land_refused TEXT NOT NULL DEFAULT '';
