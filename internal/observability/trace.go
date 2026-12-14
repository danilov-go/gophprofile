package observability

import (
	"context"
	"encoding/json"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// NewTracer инициализирует глобальный провайдер трейсов OpenTelemetry.
func NewTracer(ctx context.Context, res *resource.Resource) (func(), error) {
	exporter, err := otlptracegrpc.New(ctx)
	if err != nil {
		return nil, err
	}
	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithBatcher(exporter),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)
	otel.SetTracerProvider(tracerProvider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	return func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := tracerProvider.Shutdown(ctx); err != nil {
			otel.Handle(err)
		}
	}, nil
}

// Marshal сериализует полезную нагрузку в JSON и добавляет контекст трассировки.
func Marshal(ctx context.Context, payload any) ([]byte, error) {
	bytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	traceparent := carrier.Get("traceparent")
	if traceparent == "" {
		return bytes, nil
	}
	var trace map[string]any
	if err := json.Unmarshal(bytes, &trace); err != nil {
		return nil, err
	}
	trace["traceparent"] = traceparent
	return json.Marshal(trace)
}

// Unmarshal извлекает контекст трассировки из JSON.
func Unmarshal(ctx context.Context, payload []byte) (context.Context, error) {
	var trace struct {
		Traceparent string `json:"traceparent"`
	}
	if err := json.Unmarshal(payload, &trace); err != nil || trace.Traceparent == "" {
		return ctx, err
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{
		"traceparent": trace.Traceparent,
	}), nil
}
