-- platypus:contract enrollment_tokens accepts NULL expires_at/max_uses; older servers cannot scan unlimited tokens
--
-- PostgreSQL body of 000049_enrollment_token_unlimited.sql:
-- relax expires_at / max_uses to NULL (never expires / unlimited uses).
-- Constraint names are generated, so drop the two max_uses CHECK
-- constraints by inspecting pg_constraint rather than guessing names.

DO $$
DECLARE c record;
BEGIN
  FOR c IN
    SELECT conname
      FROM pg_constraint
     WHERE conrelid = 'enrollment_tokens'::regclass
       AND contype = 'c'
       AND pg_get_constraintdef(oid) LIKE '%max_uses%'
  LOOP
    EXECUTE format('ALTER TABLE enrollment_tokens DROP CONSTRAINT %I', c.conname);
  END LOOP;
END $$;

ALTER TABLE enrollment_tokens ALTER COLUMN expires_at DROP NOT NULL;
ALTER TABLE enrollment_tokens ALTER COLUMN max_uses DROP NOT NULL;

ALTER TABLE enrollment_tokens
    ADD CONSTRAINT enrollment_tokens_max_uses_check
    CHECK (max_uses IS NULL OR max_uses >= 1);
ALTER TABLE enrollment_tokens
    ADD CONSTRAINT enrollment_tokens_uses_check
    CHECK (uses >= 0 AND (max_uses IS NULL OR uses <= max_uses));
