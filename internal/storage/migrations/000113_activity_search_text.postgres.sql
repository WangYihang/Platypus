-- The search finds words in the first 100,000 characters of a row. A tsvector
-- holds 1 MiB, and PostgreSQL refused the whole row of a longer text.
CREATE OR REPLACE FUNCTION activities_search_vector(action TEXT, target_label TEXT, meta TEXT)
RETURNS TSVECTOR LANGUAGE sql STABLE AS $$
    SELECT to_tsvector('simple', left(regexp_replace(
        lower(unaccent(concat_ws(' ', action, target_label, meta))),
        '[^[:alnum:]]+', ' ', 'g'), 100000))
$$;

-- See 000113_activity_search_text.sql. The command comes before the meta, so that
-- all of its 64 KiB are in what the search takes.
ALTER TABLE activities ADD COLUMN full_command TEXT;
ALTER TABLE activities ADD COLUMN search_full TSVECTOR;
CREATE INDEX idx_activities_search_full ON activities USING GIN (search_full);

CREATE FUNCTION activities_search_full(action TEXT, target_label TEXT, meta TEXT, full_command TEXT)
RETURNS TSVECTOR LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN full_command IS NOT NULL
        THEN activities_search_vector(action, concat_ws(' ', target_label, full_command), meta) END
$$;

CREATE OR REPLACE FUNCTION activities_search_vec_trg() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    NEW.search_vec := activities_search_vector(NEW.action, NEW.target_label, NEW.meta);
    NEW.search_full := activities_search_full(NEW.action, NEW.target_label, NEW.meta, NEW.full_command);
    RETURN NEW;
END
$$;
