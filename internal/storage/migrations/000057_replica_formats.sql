-- Formats each replica reads (#484). During a rolling upgrade a new
-- on-disk format is written only once every live replica lists it here.
-- formats_boot_id names the boot that wrote formats: an older server
-- refreshing the same row leaves both columns alone, so its row must not
-- keep the list a newer boot of that replica advertised.
ALTER TABLE server_replicas ADD COLUMN formats TEXT NOT NULL DEFAULT '';
ALTER TABLE server_replicas ADD COLUMN formats_boot_id TEXT NOT NULL DEFAULT '';
