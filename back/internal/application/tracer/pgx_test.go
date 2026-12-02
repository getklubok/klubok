package tracer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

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
