-- +goose up
CREATE TABLE IF NOT EXISTS "avatars" (
    "user_id" CHAR(26) PRIMARY KEY REFERENCES "users" ("id") ON DELETE CASCADE,
    -- JPEG 100x100: конвертация и ресайз выполняются приложением перед записью.
    "image" BYTEA NOT NULL,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    "updated_at" TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose down
DROP TABLE IF EXISTS "avatars";
