package metrics

import (
	"context"
	"database/sql"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
)

var (
	UploadsTotal   metric.Int64Counter
	UploadDuration metric.Float64Histogram
	StorageUsage   metric.Int64UpDownCounter
	QueueDepth     metric.Int64UpDownCounter
	DBConnections  metric.Int64ObservableGauge
)

func InitMetrics(ctx context.Context) (func(), error) {
	exporter, err := otlpmetricgrpc.New(ctx)
	if err != nil {
		return nil, err
	}
	res, err := resource.New(ctx,
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
	)
	if err != nil {
		return nil, err
	}
	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(
			exporter,
			sdkmetric.WithInterval(10*time.Second),
		)),
		sdkmetric.WithResource(res),
	)
	otel.SetMeterProvider(meterProvider)
	meter := otel.Meter("gophprofile")
	UploadsTotal, err = meter.Int64Counter("avatars_uploads_total",
		metric.WithDescription("Total number of avatar uploads"),
	)
	if err != nil {
		return nil, err
	}
	UploadDuration, err = meter.Float64Histogram("avatars_upload_duration_seconds",
		metric.WithDescription("Avatar upload duration"),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10),
	)
	if err != nil {
		return nil, err
	}
	StorageUsage, err = meter.Int64UpDownCounter("avatars_storage_bytes",
		metric.WithDescription("Total storage used by avatars"),
		metric.WithUnit("By"),
	)
	if err != nil {
		return nil, err
	}
	DBConnections, err = meter.Int64ObservableGauge("db_connections",
		metric.WithDescription("Number of open DB connections"),
	)
	if err != nil {
		return nil, err
	}
	QueueDepth, err = meter.Int64UpDownCounter("queue_depth",
		metric.WithDescription("Number of pending events in queue"),
	)
	if err != nil {
		return nil, err
	}
	shutdown := func() {
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := meterProvider.Shutdown(shutdownCtx); err != nil {
			otel.Handle(err)
		}
	}
	return shutdown, nil
}

func ObserveUpload(ctx context.Context, start time.Time, err error) {
	status := "success"
	if err != nil {
		status = "error"
	}
	attributes := metric.WithAttributes(attribute.String("status", status))
	if UploadsTotal != nil {
		UploadsTotal.Add(ctx, 1, attributes)
	}
	if UploadDuration != nil {
		UploadDuration.Record(ctx, time.Since(start).Seconds(), attributes)
	}
}

func ObserveSize(ctx context.Context, userID string, deltaBytes int64) {
	if StorageUsage != nil {
		StorageUsage.Add(ctx, deltaBytes, metric.WithAttributes(
			attribute.String("user_id", userID),
		))
	}
}

func ObserveQueue(ctx context.Context, delta int64) {
	if QueueDepth != nil {
		QueueDepth.Add(ctx, delta)
	}
}

func ObserveDB(db *sql.DB) error {
	if DBConnections == nil || db == nil {
		return nil
	}
	_, err := otel.Meter("gophprofile").RegisterCallback(
		func(_ context.Context, o metric.Observer) error {
			o.ObserveInt64(DBConnections, int64(db.Stats().OpenConnections))
			return nil
		},
		DBConnections,
	)
	return err
}
