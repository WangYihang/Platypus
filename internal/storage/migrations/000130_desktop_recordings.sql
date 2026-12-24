-- Recordings of desktops (#645) are in the same table as those of terminals.
ALTER TABLE terminal_recordings ADD COLUMN kind TEXT NOT NULL DEFAULT 'terminal';
