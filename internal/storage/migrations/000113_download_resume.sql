-- The date of a file that is downloaded (#627): a request that goes on with the
-- download sees by it, and by total_bytes, whether the file changed. 0: the
-- download cannot go on, because the date is unknown or somebody canceled it.
ALTER TABLE file_transfers ADD COLUMN source_mtime_ns BIGINT NOT NULL DEFAULT 0;
