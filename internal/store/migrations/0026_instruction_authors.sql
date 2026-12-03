-- 0026: who wrote each instruction revision, kept on the revision itself (DESIGN.md 21.3.1).
--
-- author_json is '' for the human (the app), else the JSON of the agent that wrote it:
-- {"by": "orchestrator" | "lead:<slug>", "human_said": "...", "at": "..."}. It is written in
-- the same transaction as the revision, so an agent's write can never be live while it looks
-- like the human's. It replaces the kv rows 'instructions.authors.<scope>/<key>' (a JSON object
-- from revision number to author), which are copied here and removed.
ALTER TABLE instruction_revisions ADD COLUMN author_json TEXT NOT NULL DEFAULT '';

UPDATE instruction_revisions SET author_json = COALESCE((
    SELECT json_extract(kv.value, '$."' || instruction_revisions.revision || '"')
    FROM kv
    WHERE kv.key = 'instructions.authors.' || instruction_revisions.scope || '/' || instruction_revisions.key
      AND json_valid(kv.value)
), '');

DELETE FROM kv WHERE key LIKE 'instructions.authors.%';
