-- Users
CREATE TABLE IF NOT EXISTS users (
id SERIAL PRIMARY KEY,
email TEXT UNIQUE NOT NULL,
display_name TEXT NOT NULL,
created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);


-- Pantry items
CREATE TABLE IF NOT EXISTS pantry_items (
id SERIAL PRIMARY KEY,
user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
name TEXT NOT NULL,
quantity NUMERIC NOT NULL DEFAULT 0,
unit TEXT,
tags TEXT[] NOT NULL DEFAULT '{}',
created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);


CREATE INDEX IF NOT EXISTS idx_pantry_user ON pantry_items(user_id);


-- Preference profiles
CREATE TABLE IF NOT EXISTS profiles (
id SERIAL PRIMARY KEY,
user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
name TEXT NOT NULL,
kind TEXT NOT NULL,
diet TEXT,
allergies TEXT[] NOT NULL DEFAULT '{}',
dislikes TEXT[] NOT NULL DEFAULT '{}',
cuisines TEXT[] NOT NULL DEFAULT '{}',
max_time_minutes INTEGER,
difficulty TEXT,
max_ingredients INTEGER,
is_active BOOLEAN NOT NULL DEFAULT false,
created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);


CREATE INDEX IF NOT EXISTS idx_profiles_user ON profiles(user_id);


-- Only one active profile per user enforced by partial unique index
CREATE UNIQUE INDEX IF NOT EXISTS uniq_active_profile_per_user
ON profiles(user_id)
WHERE is_active = true;


-- Simple trigger to touch updated_at
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
NEW.updated_at = now();
RETURN NEW;
END; $$ LANGUAGE plpgsql;


DROP TRIGGER IF EXISTS pantry_items_set_updated_at ON pantry_items;
CREATE TRIGGER pantry_items_set_updated_at
BEFORE UPDATE ON pantry_items
FOR EACH ROW EXECUTE FUNCTION set_updated_at();


DROP TRIGGER IF EXISTS profiles_set_updated_at ON profiles;
CREATE TRIGGER profiles_set_updated_at
BEFORE UPDATE ON profiles
FOR EACH ROW EXECUTE FUNCTION set_updated_at();