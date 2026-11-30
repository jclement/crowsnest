-- 0024: pages, what an agent publishes for the human to read (DESIGN.md 24).
--
-- pages is one page: owned by a job (job_id, with its project), by a project (project_id, its
-- lead's) or by the instance (neither, the orchestrator's). name identifies it within its owner,
-- so publishing the same name again adds a version instead of a second page. title, kind and
-- version repeat the newest version's, for the lists.
--
-- page_versions is one publish: what kind of page it is (markdown, html or diff), which of its
-- files is the page itself (entry), and which agent published it. Versions are never changed.
--
-- page_files are a version's files by the path the page refers to them with. The bytes are
-- <data-dir>/pages/<sha256>, shared by every version that holds the same content; a blob no row
-- names any more is removed by the pages sweep.
--
-- page_views is the newest version each reader marked viewed. Comments on a page (not built)
-- would be rows of their own naming page_id, version and a place in it: versions are immutable,
-- so such a reference stays good.
--
-- A job's pages go with the job's record (DeleteJobs); the others stay until the human deletes
-- them.
CREATE TABLE pages (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    job_id       INTEGER NOT NULL DEFAULT 0,
    project_id   INTEGER NOT NULL DEFAULT 0,
    name         TEXT    NOT NULL,
    title        TEXT    NOT NULL,
    kind         TEXT    NOT NULL,
    version      INTEGER NOT NULL,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    UNIQUE (job_id, project_id, name)
);
CREATE INDEX pages_updated ON pages (updated_at);

CREATE TABLE page_versions (
    page_id      INTEGER NOT NULL,
    version      INTEGER NOT NULL,
    title        TEXT    NOT NULL,
    kind         TEXT    NOT NULL,                -- markdown | html | diff
    entry        TEXT    NOT NULL,
    agent        TEXT    NOT NULL DEFAULT '',     -- who published it, as the app names agents
    size         INTEGER NOT NULL,
    published_at INTEGER NOT NULL,
    PRIMARY KEY (page_id, version)
);

CREATE TABLE page_files (
    page_id      INTEGER NOT NULL,
    version      INTEGER NOT NULL,
    path         TEXT    NOT NULL,
    type         TEXT    NOT NULL,
    size         INTEGER NOT NULL,
    sha256       TEXT    NOT NULL,
    PRIMARY KEY (page_id, version, path)
);
CREATE INDEX page_files_sha ON page_files (sha256);

CREATE TABLE page_views (
    page_id      INTEGER NOT NULL,
    reviewer     TEXT    NOT NULL DEFAULT 'you',
    version      INTEGER NOT NULL,
    viewed_at    INTEGER NOT NULL,
    PRIMARY KEY (page_id, reviewer)
);
