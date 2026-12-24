-- full_command is the complete command of a row whose meta has it shortened. Only
-- those who may read command history see it, so the index of all rows does not
-- have it. These rows are in a second one, with all their text.
ALTER TABLE activities ADD COLUMN full_command TEXT;

CREATE VIRTUAL TABLE activities_fts_full USING fts5(
    action,
    target_label,
    meta,
    full_command,
    content='activities',
    content_rowid='id',
    tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER activities_fts_full_ai AFTER INSERT ON activities WHEN new.full_command IS NOT NULL BEGIN
    INSERT INTO activities_fts_full(rowid, action, target_label, meta, full_command)
    VALUES (new.id, new.action, new.target_label, new.meta, new.full_command);
END;

CREATE TRIGGER activities_fts_full_ad AFTER DELETE ON activities WHEN old.full_command IS NOT NULL BEGIN
    INSERT INTO activities_fts_full(activities_fts_full, rowid, action, target_label, meta, full_command)
    VALUES ('delete', old.id, old.action, old.target_label, old.meta, old.full_command);
END;

-- Nothing gives a row its command later or takes it away.
CREATE TRIGGER activities_fts_full_au AFTER UPDATE OF action, target_label, meta ON activities WHEN old.full_command IS NOT NULL BEGIN
    INSERT INTO activities_fts_full(activities_fts_full, rowid, action, target_label, meta, full_command)
    VALUES ('delete', old.id, old.action, old.target_label, old.meta, old.full_command);
    INSERT INTO activities_fts_full(rowid, action, target_label, meta, full_command)
    VALUES (new.id, new.action, new.target_label, new.meta, new.full_command);
END;
