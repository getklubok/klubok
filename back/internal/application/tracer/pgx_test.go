package tracer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"unsafe"

	"github.com/jackc/pgx/v5"
	"github.com/ogen-go/ogen/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.30.0"
	"go.opentelemetry.io/otel/trace"
)

func TestQueryName(t *testing.T) {
	tests := []struct {
		name string
		sql  string
		want string
	}{
		{name: "select", sql: "SELECT * FROM users", want: "SELECT"},
		{name: "lowercase insert", sql: "  insert into users values ($1)", want: "INSERT"},
		{name: "sqlc query name", sql: "-- name: AuthCodeCancelOld :exec\nDELETE FROM auth_codes", want: "AuthCodeCancelOld"},
		{name: "sqlc query name without fields", sql: "-- name:", want: "--"},
		{name: "sqlc query name with blank fields", sql: "-- name:   ", want: "--"},
		{name: "empty", sql: "", want: "query"},
		{name: "whitespace", sql: " \n\t ", want: "query"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, queryName(tt.sql))
		})
	}
}

func TestPGXTraceQuery(t *testing.T) {
	recorder := setupTestProvider(t)
	pgxTracer := NewPGX()

	ctx, parent := otel.Tracer("test").Start(context.Background(), "request")
	defer parent.End()

	ctx = pgxTracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "select * from users"})
	pgxTracer.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{Err: errors.New("boom")})

	spans := recorder.Ended()
	require.Len(t, spans, 1)

	span := spans[0]
	assert.Equal(t, "SELECT", span.Name())
	assert.Equal(t, trace.SpanKindClient, span.SpanKind())
	assert.Equal(t, parent.SpanContext().SpanID(), span.Parent().SpanID())
	assert.Equal(t, codes.Error, span.Status().Code)

	system, ok := findAttr(span.Attributes(), semconv.DBSystemNameKey)
	require.True(t, ok)
	assert.Equal(t, "postgresql", system.AsString())
}

func TestPGXTraceQuery_DatabaseAttribute(t *testing.T) {
	recorder := setupTestProvider(t)
	pgxTracer := NewPGX()

	ctx := pgxTracer.TraceQueryStart(context.Background(), connWithDatabase(t, "klubok"), pgx.TraceQueryStartData{SQL: "select 1"})
	pgxTracer.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{})

	spans := recorder.Ended()
	require.Len(t, spans, 1)

	db, ok := findAttr(spans[0].Attributes(), semconv.DBNamespaceKey)
	require.True(t, ok)
	assert.Equal(t, "klubok", db.AsString())
}

// connWithDatabase создаёт pgx.Conn без подключения к БД: трейсеру нужен
// только Config().Database.
func connWithDatabase(t *testing.T, database string) *pgx.Conn {
	t.Helper()

	cfg, err := pgx.ParseConfig("postgres://user:pass@localhost:5432/" + database)
	require.NoError(t, err)

	conn := &pgx.Conn{}
	field := reflect.ValueOf(conn).Elem().FieldByName("config")
	reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Set(reflect.ValueOf(cfg))

	return conn
}

func TestOgenMiddleware_Error(t *testing.T) {
	recorder := setupTestProvider(t)

	ctx, parent := otel.Tracer("test").Start(context.Background(), "request")
	defer parent.End()

	handlerErr := errors.New("handler failed")
	_, err := OgenMiddleware()(middleware.Request{
		Context:       ctx,
		OperationName: "DiagramCreate",
	}, func(middleware.Request) (middleware.Response, error) {
		return middleware.Response{}, handlerErr
	})
	require.ErrorIs(t, err, handlerErr)

	spans := recorder.Ended()
	require.Len(t, spans, 1)
	assert.Equal(t, codes.Error, spans[0].Status().Code)

	events := spans[0].Events()
	require.Len(t, events, 1)
	assert.Equal(t, "exception", events[0].Name)
}

// FuzzQueryName проверяет, что SQL-текст запроса не попадает в атрибуты span'а
// (в них бывают персональные данные), а имя span'а остаётся одним токеном.
func FuzzQueryName(f *testing.F) {
	for _, seed := range []string{
		"SELECT * FROM users",
		"  insert into users values ($1)",
		"-- name: AuthCodeCancelOld :exec\nDELETE FROM auth_codes",
		"select 'secret' from users where email = $1",
		"",
		" \n\t ",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, sql string) {
		recorder := setupTestProvider(t)
		pgxTracer := NewPGX()

		ctx := pgxTracer.TraceQueryStart(context.Background(), nil, pgx.TraceQueryStartData{SQL: sql})
		pgxTracer.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{})

		spans := recorder.Ended()
		require.Len(t, spans, 1)

		assert.NotContains(t, spans[0].Name(), " ")
		for _, attr := range spans[0].Attributes() {
			assert.Equal(t, semconv.DBSystemNameKey, attr.Key)
		}
	})
}

func TestOgenMiddleware(t *testing.T) {
	tests := []struct {
		name       string
		withParent bool
		wantSpans  int
	}{
		{name: "traced request", withParent: true, wantSpans: 1},
		{name: "request without parent is not traced", wantSpans: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := setupTestProvider(t)

			ctx := context.Background()
			var parent trace.Span
			if tt.withParent {
				ctx, parent = otel.Tracer("test").Start(ctx, "request")
				defer parent.End()
			}

			req := middleware.Request{
				Context:       ctx,
				OperationName: "DiagramCreate",
				Raw:           httptest.NewRequestWithContext(ctx, http.MethodPost, "/diagrams", nil),
			}

			called := false
			_, err := OgenMiddleware()(req, func(next middleware.Request) (middleware.Response, error) {
				called = true

				return middleware.Response{}, nil
			})
			require.NoError(t, err)
			assert.True(t, called)

			spans := recorder.Ended()
			require.Len(t, spans, tt.wantSpans)
			if tt.wantSpans == 0 {
				return
			}

			assert.Equal(t, "DiagramCreate", spans[0].Name())
			assert.Equal(t, parent.SpanContext().SpanID(), spans[0].Parent().SpanID())
		})
	}
}
