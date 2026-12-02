package tracer

import (
	"github.com/ogen-go/ogen/middleware"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const ogenTracerName = "klubok/http"

// OgenMiddleware создаёт span хендлера с именем ogen-операции. Запросы без
// родительского span'а (health, embed) не трассируются.
func OgenMiddleware() middleware.Middleware {
	return func(req middleware.Request, next middleware.Next) (middleware.Response, error) {
		if !trace.SpanFromContext(req.Context).SpanContext().IsValid() {
			return next(req)
		}

		ctx, span := otel.Tracer(ogenTracerName).Start(req.Context, req.OperationName,
			trace.WithSpanKind(trace.SpanKindInternal),
		)
		defer span.End()

		req.SetContext(ctx)

		resp, err := next(req)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}

		return resp, err
	}
}
