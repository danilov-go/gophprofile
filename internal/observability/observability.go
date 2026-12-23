package observability

import (
	"context"

	"go.opentelemetry.io/otel/sdk/resource"
)

// NewResource создаёт общий ресурс OpenTelemetry.
func NewResource(ctx context.Context) (*resource.Resource, error) {
	return resource.New(ctx,
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
	)
}
