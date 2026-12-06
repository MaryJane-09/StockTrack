-- StockTrack initial schema.
-- Run migrations in order in the Supabase SQL Editor.

CREATE TABLE IF NOT EXISTS items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0),
    total_quantity INTEGER NOT NULL CHECK (total_quantity >= 0),
    available_quantity INTEGER NOT NULL CHECK (available_quantity >= 0),
    archived BOOLEAN NOT NULL DEFAULT FALSE,
    CHECK (available_quantity <= total_quantity)
);

CREATE TABLE IF NOT EXISTS students (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL CHECK (LENGTH(TRIM(name)) > 0)
);

CREATE TABLE IF NOT EXISTS borrow_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    student_id UUID NOT NULL REFERENCES students(id) ON DELETE RESTRICT,
    item_id UUID NOT NULL REFERENCES items(id) ON DELETE RESTRICT,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    returned_quantity INTEGER NOT NULL DEFAULT 0,
    borrowed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (returned_quantity >= 0),
    CHECK (returned_quantity <= quantity)
);

CREATE INDEX IF NOT EXISTS idx_borrow_records_student_id
    ON borrow_records(student_id);

CREATE INDEX IF NOT EXISTS idx_borrow_records_item_id
    ON borrow_records(item_id);

CREATE INDEX IF NOT EXISTS idx_items_active_name
    ON items(name)
    WHERE archived = FALSE;
