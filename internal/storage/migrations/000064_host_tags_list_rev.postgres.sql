-- PostgreSQL body of 000064_host_tags_list_rev.sql: a host tag change
-- moves the project's host-list revision, through the baseline's
-- host_list_rev_bump().

CREATE TRIGGER host_list_rev_tag_insert AFTER INSERT ON host_tags
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_tag_update AFTER UPDATE ON host_tags
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
CREATE TRIGGER host_list_rev_tag_delete AFTER DELETE ON host_tags
    FOR EACH ROW EXECUTE FUNCTION host_list_rev_bump();
