-- The texts that the server writes, by code and values as JSON, so that the web
-- UI can show them in other languages (see internal/sentence). '' for none: what
-- an older server stored stays in English.
ALTER TABLE alerts ADD COLUMN texts TEXT NOT NULL DEFAULT ''; -- title and detail
ALTER TABLE alerts ADD COLUMN resolved_text TEXT NOT NULL DEFAULT '';
ALTER TABLE inspection_results ADD COLUMN reason_text TEXT NOT NULL DEFAULT '';
