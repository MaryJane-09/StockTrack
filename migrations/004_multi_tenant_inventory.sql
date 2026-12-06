-- Stockra multi-organisation foundation.
-- Run after 001_init.sql, 002_student_names.sql, and 003_auth.sql.
-- This migration preserves existing inventory, people, borrowing records and accounts.

CREATE TABLE IF NOT EXISTS institutions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    institution_type TEXT NOT NULL
        CHECK (institution_type IN ('school', 'business', 'healthcare', 'warehouse', 'nonprofit', 'other')),
    slug TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS institution_memberships (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    institution_id UUID NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('admin', 'staff')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (institution_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_institution_memberships_user
    ON institution_memberships(user_id, is_active);
CREATE INDEX IF NOT EXISTS idx_institution_memberships_institution
    ON institution_memberships(institution_id, role, is_active);

-- Existing Stockra records are retained in one clearly named legacy workspace.
INSERT INTO institutions (name, institution_type, slug)
VALUES ('Stockra Workspace', 'other', 'legacy-stockra-workspace')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO institution_memberships (institution_id, user_id, role, is_active, created_by)
SELECT i.id, u.id, u.role, u.is_active, u.created_by
FROM users u
CROSS JOIN institutions i
WHERE i.slug = 'legacy-stockra-workspace'
  AND NOT EXISTS (
      SELECT 1 FROM institution_memberships existing
      WHERE existing.user_id = u.id
  )
ON CONFLICT (institution_id, user_id) DO NOTHING;

-- During a rolling deployment, the old application may still create users
-- without an explicit membership. Default those users to the legacy workspace.
-- The new application sets this transaction-local value before inserting a
-- user so the trigger creates membership in the new user's actual organisation.
CREATE OR REPLACE FUNCTION stockra_assign_new_user_membership()
RETURNS trigger AS $assign_user_membership$
DECLARE
    target_institution UUID;
BEGIN
    target_institution := NULLIF(
        current_setting('stockra.membership_institution_id', TRUE), ''
    )::UUID;

    IF target_institution IS NULL THEN
        SELECT id INTO target_institution
        FROM institutions
        WHERE slug = 'legacy-stockra-workspace';
    END IF;

    IF target_institution IS NULL THEN
        RAISE EXCEPTION 'default Stockra workspace is missing';
    END IF;

    INSERT INTO institution_memberships (
        institution_id, user_id, role, is_active, created_by
    )
    VALUES (
        target_institution, NEW.id, NEW.role, NEW.is_active, NEW.created_by
    )
    ON CONFLICT (institution_id, user_id) DO NOTHING;

    RETURN NEW;
END
$assign_user_membership$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS stockra_users_assign_membership ON users;
CREATE TRIGGER stockra_users_assign_membership
    AFTER INSERT ON users
    FOR EACH ROW EXECUTE FUNCTION stockra_assign_new_user_membership();

-- A session is always bound to one institution membership.
ALTER TABLE user_sessions
    ADD COLUMN IF NOT EXISTS institution_id UUID;

UPDATE user_sessions
SET institution_id = (
    SELECT id FROM institutions WHERE slug = 'legacy-stockra-workspace'
)
WHERE institution_id IS NULL;

ALTER TABLE user_sessions
    ALTER COLUMN institution_id SET NOT NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'user_sessions'::regclass
          AND conname = 'user_sessions_institution_fk'
    ) THEN
        ALTER TABLE user_sessions
            ADD CONSTRAINT user_sessions_institution_fk
            FOREIGN KEY (institution_id) REFERENCES institutions(id) ON DELETE CASCADE;
    END IF;
END
$$;

-- Move the school-specific directory to a neutral people table without losing IDs.
-- Keep an automatically updatable students view so the old application can run
-- until the new organisation-aware release is deployed.
DO $migration$
BEGIN
    IF to_regclass('people') IS NULL AND to_regclass('students') IS NOT NULL THEN
        ALTER TABLE students RENAME TO people;
    END IF;

    IF to_regclass('students') IS NULL THEN
        EXECUTE 'CREATE VIEW students AS SELECT id, name FROM people';
    END IF;
END
$migration$;

ALTER TABLE items
    ADD COLUMN IF NOT EXISTS institution_id UUID;
ALTER TABLE items
    ADD COLUMN IF NOT EXISTS item_type TEXT NOT NULL DEFAULT 'asset';

UPDATE items
SET institution_id = (
    SELECT id FROM institutions WHERE slug = 'legacy-stockra-workspace'
)
WHERE institution_id IS NULL;

ALTER TABLE items
    ALTER COLUMN institution_id SET NOT NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'items'::regclass
          AND conname = 'items_item_type_check'
    ) THEN
        ALTER TABLE items
            ADD CONSTRAINT items_item_type_check
            CHECK (item_type IN ('asset', 'stock'));
    END IF;
END
$$;

ALTER TABLE people
    ADD COLUMN IF NOT EXISTS institution_id UUID;

UPDATE people
SET institution_id = (
    SELECT id FROM institutions WHERE slug = 'legacy-stockra-workspace'
)
WHERE institution_id IS NULL;

ALTER TABLE people
    ALTER COLUMN institution_id SET NOT NULL;

ALTER TABLE borrow_records
    ADD COLUMN IF NOT EXISTS institution_id UUID;
ALTER TABLE borrow_records
    ADD COLUMN IF NOT EXISTS person_id UUID;

UPDATE borrow_records
SET institution_id = (
    SELECT id FROM institutions WHERE slug = 'legacy-stockra-workspace'
)
WHERE institution_id IS NULL;

UPDATE borrow_records
SET person_id = student_id
WHERE person_id IS NULL;

ALTER TABLE borrow_records
    ALTER COLUMN institution_id SET NOT NULL;
ALTER TABLE borrow_records
    ALTER COLUMN person_id SET NOT NULL;

-- Old application requests can omit institution_id and use student_id.
-- New requests provide institution_id and person_id. These defaults and
-- compatibility triggers let both versions operate during a rolling deploy.
CREATE OR REPLACE FUNCTION stockra_fill_legacy_institution()
RETURNS trigger AS $fill_legacy$
BEGIN
    IF NEW.institution_id IS NULL THEN
        SELECT id INTO NEW.institution_id
        FROM institutions
        WHERE slug = 'legacy-stockra-workspace';
    END IF;
    IF NEW.institution_id IS NULL THEN
        RAISE EXCEPTION 'legacy Stockra workspace is missing';
    END IF;
    RETURN NEW;
END
$fill_legacy$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION stockra_sync_borrow_record_person()
RETURNS trigger AS $sync_borrow_person$
BEGIN
    IF NEW.person_id IS NULL THEN
        NEW.person_id := NEW.student_id;
    END IF;
    IF NEW.student_id IS NULL THEN
        NEW.student_id := NEW.person_id;
    END IF;
    RETURN NEW;
END
$sync_borrow_person$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS stockra_items_legacy_institution ON items;
CREATE TRIGGER stockra_items_legacy_institution
    BEFORE INSERT ON items
    FOR EACH ROW EXECUTE FUNCTION stockra_fill_legacy_institution();

DROP TRIGGER IF EXISTS stockra_people_legacy_institution ON people;
CREATE TRIGGER stockra_people_legacy_institution
    BEFORE INSERT ON people
    FOR EACH ROW EXECUTE FUNCTION stockra_fill_legacy_institution();

DROP TRIGGER IF EXISTS stockra_sessions_legacy_institution ON user_sessions;
CREATE TRIGGER stockra_sessions_legacy_institution
    BEFORE INSERT ON user_sessions
    FOR EACH ROW EXECUTE FUNCTION stockra_fill_legacy_institution();

DROP TRIGGER IF EXISTS stockra_borrow_records_legacy_institution ON borrow_records;
CREATE TRIGGER stockra_borrow_records_legacy_institution
    BEFORE INSERT ON borrow_records
    FOR EACH ROW EXECUTE FUNCTION stockra_fill_legacy_institution();

DROP TRIGGER IF EXISTS stockra_borrow_records_person_compat ON borrow_records;
CREATE TRIGGER stockra_borrow_records_person_compat
    BEFORE INSERT OR UPDATE ON borrow_records
    FOR EACH ROW EXECUTE FUNCTION stockra_sync_borrow_record_person();

-- Composite keys ensure that a record cannot point across institutions,
-- even if an application query accidentally supplies another tenant's UUID.
DO $tenant_constraints$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'items'::regclass
          AND conname = 'items_institution_id_fk'
    ) THEN
        ALTER TABLE items
            ADD CONSTRAINT items_institution_id_fk
            FOREIGN KEY (institution_id)
            REFERENCES institutions(id) ON DELETE RESTRICT;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'people'::regclass
          AND conname = 'people_institution_id_fk'
    ) THEN
        ALTER TABLE people
            ADD CONSTRAINT people_institution_id_fk
            FOREIGN KEY (institution_id)
            REFERENCES institutions(id) ON DELETE RESTRICT;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'borrow_records'::regclass
          AND conname = 'borrow_records_institution_id_fk'
    ) THEN
        ALTER TABLE borrow_records
            ADD CONSTRAINT borrow_records_institution_id_fk
            FOREIGN KEY (institution_id)
            REFERENCES institutions(id) ON DELETE RESTRICT;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'items'::regclass
          AND conname = 'items_id_institution_unique'
    ) THEN
        ALTER TABLE items
            ADD CONSTRAINT items_id_institution_unique UNIQUE (id, institution_id);
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'people'::regclass
          AND conname = 'people_id_institution_unique'
    ) THEN
        ALTER TABLE people
            ADD CONSTRAINT people_id_institution_unique UNIQUE (id, institution_id);
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'borrow_records'::regclass
          AND conname = 'borrow_records_item_institution_fk'
    ) THEN
        ALTER TABLE borrow_records
            ADD CONSTRAINT borrow_records_item_institution_fk
            FOREIGN KEY (item_id, institution_id)
            REFERENCES items(id, institution_id) ON DELETE RESTRICT;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'borrow_records'::regclass
          AND conname = 'borrow_records_person_institution_fk'
    ) THEN
        ALTER TABLE borrow_records
            ADD CONSTRAINT borrow_records_person_institution_fk
            FOREIGN KEY (person_id, institution_id)
            REFERENCES people(id, institution_id) ON DELETE RESTRICT;
    END IF;
END
$tenant_constraints$;;

CREATE INDEX IF NOT EXISTS idx_items_institution_active_name
    ON items(institution_id, name)
    WHERE archived = FALSE;
CREATE INDEX IF NOT EXISTS idx_people_institution_name
    ON people(institution_id, name);
CREATE INDEX IF NOT EXISTS idx_borrow_records_institution_time
    ON borrow_records(institution_id, borrowed_at DESC);

-- Consumable stock is issued/used, not borrowed and returned.
CREATE TABLE IF NOT EXISTS stock_issues (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    institution_id UUID NOT NULL REFERENCES institutions(id) ON DELETE CASCADE,
    item_id UUID NOT NULL,
    person_id UUID,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    notes TEXT NOT NULL DEFAULT '',
    issued_by UUID REFERENCES users(id) ON DELETE SET NULL,
    issued_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT stock_issues_item_institution_fk
        FOREIGN KEY (item_id, institution_id)
        REFERENCES items(id, institution_id) ON DELETE RESTRICT,
    CONSTRAINT stock_issues_person_institution_fk
        FOREIGN KEY (person_id, institution_id)
        REFERENCES people(id, institution_id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_stock_issues_institution_time
    ON stock_issues(institution_id, issued_at DESC);
CREATE INDEX IF NOT EXISTS idx_stock_issues_item
    ON stock_issues(item_id, issued_at DESC);
