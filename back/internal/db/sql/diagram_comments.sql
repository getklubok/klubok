-- name: DiagramCommentCreate :one
INSERT INTO diagram_comments (id, diagram_id, diagram_shape_id, user_id, text)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: DiagramCommentBulkInsert :copyfrom
INSERT INTO diagram_comments (id, diagram_id, diagram_shape_id, user_id, text, created_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: DiagramCommentList :many
SELECT
    diagram_comments.*,
    users.username AS user_name,
    CASE
        WHEN diagram_comments.user_id = $3 THEN false
        WHEN diagram_comments.created_at > COALESCE(
            (
                SELECT diagram_comment_reads.last_read_at
                FROM diagram_comment_reads
                WHERE diagram_comment_reads.diagram_shape_id = diagram_comments.diagram_shape_id
                    AND diagram_comment_reads.user_id = $3
            ),
            'epoch'::timestamptz
        ) THEN true
        ELSE false
    END AS is_unread
FROM diagram_comments
JOIN users
    ON users.id = diagram_comments.user_id
WHERE diagram_comments.diagram_id = $1
    AND diagram_comments.diagram_shape_id = $2
ORDER BY diagram_comments.created_at ASC;

-- name: DiagramCommentFlatList :many
SELECT * FROM diagram_comments
WHERE diagram_id = $1
ORDER BY created_at;

-- name: DiagramCommentClear :exec
DELETE FROM diagram_comments
WHERE diagram_id = $1
    AND diagram_shape_id = $2;

-- name: DiagramCommentStats :many
SELECT
    diagram_comments.diagram_shape_id AS shape_id,
    COUNT(*) AS comment_count,
    COUNT(*) FILTER (
        WHERE diagram_comments.user_id != sqlc.narg(user_id)
            AND diagram_comments.created_at > COALESCE(
                (
                    SELECT diagram_comment_reads.last_read_at
                    FROM diagram_comment_reads
                    WHERE diagram_comment_reads.diagram_shape_id = diagram_comments.diagram_shape_id
                        AND diagram_comment_reads.user_id = sqlc.narg(user_id)
                ),
                'epoch'::timestamptz
            )
    ) AS unread_count
FROM diagram_comments
WHERE diagram_comments.diagram_id = $1
GROUP BY diagram_comments.diagram_shape_id;

-- name: DiagramCommentReadUpsert :exec
INSERT INTO diagram_comment_reads (diagram_shape_id, user_id, last_read_at)
SELECT comments.diagram_shape_id, $4, comments.created_at
FROM diagram_comments AS comments
WHERE comments.id = $1
    AND comments.diagram_id = $2
    AND comments.diagram_shape_id = $3
ON CONFLICT (diagram_shape_id, user_id) DO UPDATE
SET last_read_at = GREATEST(diagram_comment_reads.last_read_at, EXCLUDED.last_read_at);
