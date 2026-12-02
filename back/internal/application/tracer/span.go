package tracer

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

const serviceTracerName = "klubok/service"

// Start начинает дочерний span слоя сервиса.
func Start(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer(serviceTracerName).Start(ctx, name,
		trace.WithSpanKind(trace.SpanKindInternal),
	)
}
