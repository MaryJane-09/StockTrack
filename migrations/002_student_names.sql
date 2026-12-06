-- Add student names to databases created with the original StockTrack schema.
-- Safe to run more than once.

ALTER TABLE students
    ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT 'Unnamed student';
