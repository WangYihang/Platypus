-- Host tags in the fleet list (#503): GET /projects/:pid/hosts now
-- returns each host's tags and can filter by them, so a tag change has
-- to move the project's host-list revision (000044) like any other
-- change the list shows. Otherwise an unchanged ETag would answer 304
-- and the fleet would keep showing the old tags.

CREATE TRIGGER host_list_rev_tag_insert AFTER INSERT ON host_tags BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_tag_update AFTER UPDATE ON host_tags BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (new.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;

CREATE TRIGGER host_list_rev_tag_delete AFTER DELETE ON host_tags BEGIN
    INSERT INTO host_list_revs (project_id, rev) VALUES (old.project_id, 1)
    ON CONFLICT(project_id) DO UPDATE SET rev = rev + 1;
END;
