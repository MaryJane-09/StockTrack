-- Stockra organisation workspaces and tenant ownership.
-- Run after 003_auth.sql. Safe to run more than once.
-- Existing records are assigned to one legacy school workspace.

CREATE TABLE IF NOT EXISTS organizations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL CHECK (LENGTH(BTRIM(name)) BETWEEN 2 AND 160),
    organization_type TEXT NOT NULL DEFAULT 'school'
        CHECK (organization_type IN ('school')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS organization_memberships (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'staff' CHECK (role IN ('admin', 'staff')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_org_memberships_user
    ON organization_memberships(user_id);
CREATE INDEX IF NOT EXISTS idx_org_memberships_org_role
    ON organization_memberships(organization_id, role);

ALTER TABLE users ADD COLUMN IF NOT EXISTS organization_id UUID;
ALTER TABLE items ADD COLUMN IF NOT EXISTS organization_id UUID;
ALTER TABLE students ADD COLUMN IF NOT EXISTS organization_id UUID;
ALTER TABLE borrow_records ADD COLUMN IF NOT EXISTS organization_id UUID;

-- Create a single legacy workspace only when there is existing data to preserve.
INSERT INTO organizations (name, organization_type)
SELECT 'My School', 'school'
WHERE (EXISTS (SELECT 1 FROM users)
    OR EXISTS (SELECT 1 FROM items)
    OR EXISTS (SELECT 1 FROM students))
  AND NOT EXISTS (
      SELECT 1 FROM organizations WHERE name = 'My School'
  );

-- Backfill every existing row into the same workspace so historic borrowing
-- relationships remain intact. New workspaces are created by registration.
WITH legacy AS (
    SELECT id FROM organizations
    WHERE name = 'My School'
    ORDER BY created_at
    LIMIT 1
)
UPDATE users
SET organization_id = (SELECT id FROM legacy)
WHERE organization_id IS NULL
  AND EXISTS (SELECT 1 FROM legacy);

WITH legacy AS (
    SELECT id FROM organizations
    WHERE name = 'My School'
    ORDER BY created_at
    LIMIT 1
)
UPDATE items
SET organization_id = (SELECT id FROM legacy)
WHERE organization_id IS NULL
  AND EXISTS (SELECT 1 FROM legacy);

WITH legacy AS (
    SELECT id FROM organizations
    WHERE name = 'My School'
    ORDER BY created_at
    LIMIT 1
)
UPDATE students
SET organization_id = (SELECT id FROM legacy)
WHERE organization_id IS NULL
  AND EXISTS (SELECT 1 FROM legacy);

WITH legacy AS (
    SELECT id FROM organizations
    WHERE name = 'My School'
    ORDER BY created_at
    LIMIT 1
)
UPDATE borrow_records
SET organization_id = (SELECT id FROM legacy)
WHERE organization_id IS NULL
  AND EXISTS (SELECT 1 FROM legacy);

-- Memberships mirror existing account roles in the legacy workspace.
INSERT INTO organization_memberships (organization_id, user_id, role)
SELECT organization_id, id, role
FROM users
WHERE organization_id IS NOT NULL
ON CONFLICT (organization_id, user_id) DO NOTHING;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE organization_id IS NULL)
       OR EXISTS (SELECT 1 FROM items WHERE organization_id IS NULL)
       OR EXISTS (SELECT 1 FROM students WHERE organization_id IS NULL)
       OR EXISTS (SELECT 1 FROM borrow_records WHERE organization_id IS NULL) THEN
        RAISE EXCEPTION 'Stockra workspace backfill incomplete; resolve unassigned rows before enforcing tenant ownership';
    END IF;
END
$$;

ALTER TABLE users ALTER COLUMN organization_id SET NOT NULL;
ALTER TABLE items ALTER COLUMN organization_id SET NOT NULL;
ALTER TABLE students ALTER COLUMN organization_id SET NOT NULL;
ALTER TABLE borrow_records ALTER COLUMN organization_id SET NOT NULL;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'users_organization_fk') THEN
        ALTER TABLE users ADD CONSTRAINT users_organization_fk
            FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE RESTRICT;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'items_organization_fk') THEN
        ALTER TABLE items ADD CONSTRAINT items_organization_fk
            FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE RESTRICT;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'students_organization_fk') THEN
        ALTER TABLE students ADD CONSTRAINT students_organization_fk
            FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE RESTRICT;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'borrow_records_organization_fk') THEN
        ALTER TABLE borrow_records ADD CONSTRAINT borrow_records_organization_fk
            FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE RESTRICT;
    END IF;
END
$$;

CREATE INDEX IF NOT EXISTS idx_users_organization_id ON users(organization_id);
CREATE INDEX IF NOT EXISTS idx_items_organization_active_name
    ON items(organization_id, name) WHERE archived = FALSE;
CREATE INDEX IF NOT EXISTS idx_students_organization_name
    ON students(organization_id, name);
CREATE INDEX IF NOT EXISTS idx_borrow_records_organization_date
    ON borrow_records(organization_id, borrowed_at DESC);

-- Composite keys and foreign keys prevent a borrowing record from linking
-- a student or item belonging to a different school.
CREATE UNIQUE INDEX IF NOT EXISTS uq_items_id_organization
    ON items(id, organization_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_students_id_organization
    ON students(id, organization_id);

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'borrow_student_same_organization_fk') THEN
        ALTER TABLE borrow_records ADD CONSTRAINT borrow_student_same_organization_fk
            FOREIGN KEY (student_id, organization_id)
            REFERENCES students(id, organization_id) ON DELETE RESTRICT;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'borrow_item_same_organization_fk') THEN
        ALTER TABLE borrow_records ADD CONSTRAINT borrow_item_same_organization_fk
            FOREIGN KEY (item_id, organization_id)
            REFERENCES items(id, organization_id) ON DELETE RESTRICT;
    END IF;
END
$$;
