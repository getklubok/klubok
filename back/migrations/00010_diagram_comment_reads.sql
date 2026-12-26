-- +goose up
CREATE TABLE
    IF NOT EXISTS "diagram_comment_reads" (
        "diagram_shape_id" CHAR(26) NOT NULL REFERENCES "diagram_shapes" ("id") ON DELETE CASCADE,
        "user_id" CHAR(26) NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
        -- Момент последнего прочитанного комментария треда.
        "last_read_at" TIMESTAMPTZ NOT NULL,
        PRIMARY KEY ("diagram_shape_id", "user_id")
    );

-- Непрочитанные считаются по комментариям диаграммы: без индекса список
-- диаграмм сканирует diagram_comments на каждую строку (O(диаграмм × комментариев)).
-- skein:ignore index-concurrent
CREATE INDEX IF NOT EXISTS "diagram_comments__diagram_id__idx" ON "diagram_comments" ("diagram_id");

-- Backfill: до появления прочитанности все существующие комментарии считались прочитанными.
INSERT INTO
    "diagram_comment_reads" ("diagram_shape_id", "user_id", "last_read_at")
SELECT
    c."diagram_shape_id",
    collab."user_id",
    MAX(c."created_at")
FROM
    "diagram_comments" AS c
    JOIN "diagram_collaborators" AS collab ON collab."diagram_id" = c."diagram_id"
GROUP BY
    c."diagram_shape_id",
    collab."user_id" ON CONFLICT ("diagram_shape_id", "user_id") DO NOTHING;

-- +goose down
DROP TABLE IF EXISTS "diagram_comment_reads";
