-- The certificate of each desktop that speaks RDP, as a user accepted it (#645):
-- another one may be somebody else's. sha256 is of the whole certificate, in hex.
CREATE TABLE desktop_certificates (
    host_id     TEXT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    port        BIGINT NOT NULL,
    sha256      TEXT NOT NULL,
    PRIMARY KEY (host_id, port)
);
