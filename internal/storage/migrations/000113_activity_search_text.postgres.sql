-- The search finds words in the first 100,000 characters of a row. A tsvector
-- holds 1 MiB, and PostgreSQL refused the whole row of a longer text.
CREATE OR REPLACE FUNCTION activities_search_vector(action TEXT, target_label TEXT, meta TEXT)
RETURNS TSVECTOR LANGUAGE sql STABLE AS $$
    SELECT to_tsvector('simple', left(regexp_replace(
        lower(unaccent(concat_ws(' ', action, target_label, meta))),
        '[^[:alnum:]]+', ' ', 'g'), 100000))
$$;
