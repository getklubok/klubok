package tracer

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.30.0"
	"go.opentelemetry.io/otel/trace"
)

const pgxTracerName = "klubok/db"

// PGX создаёт span на каждый запрос к PostgreSQL.
type PGX struct{}

var _ pgx.QueryTracer = (*PGX)(nil)

// NewPGX возвращает трейсер запросов для pgx.
func NewPGX() *PGX {
	return &PGX{}
}

// TraceQueryStart начинает span запроса. Аргументы не пишутся: в них бывают персональные данные.
func (*PGX) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	attrs := []attribute.KeyValue{
		semconv.DBSystemNamePostgreSQL,
	}
	if conn != nil && conn.Config().Database != "" {
		attrs = append(attrs, semconv.DBNamespace(conn.Config().Database))
	}

	ctx, _ = otel.Tracer(pgxTracerName).Start(ctx, queryName(data.SQL),
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attrs...),
	)

	return ctx
}

// TraceQueryEnd завершает span и помечает ошибку запроса.
func (*PGX) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	span := trace.SpanFromContext(ctx)

	if data.Err != nil {
		span.RecordError(data.Err)
		span.SetStatus(codes.Error, data.Err.Error())
	}

	span.End()
}

// queryName берёт имя sqlc-запроса или первое слово SQL, чтобы имя span'а не зависело от данных.
func queryName(sql string) string {
	sql = strings.TrimSpace(sql)

	if rest, ok := strings.CutPrefix(sql, "-- name:"); ok {
		if fields := strings.Fields(rest); len(fields) > 0 {
			return fields[0]
		}
	}

	fields := strings.Fields(sql)
	if len(fields) == 0 {
		return "query"
	}

	return strings.ToUpper(fields[0])
}
