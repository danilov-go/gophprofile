package observability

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

// Metrics определяет метрики приложения.
type Metrics struct {
	meter          metric.Meter
	uploadsTotal   metric.Int64Counter
	uploadDuration metric.Float64Histogram
	storageUsage   metric.Int64UpDownCounter
	queueDepth     metric.Int64UpDownCounter
	dbConnections  metric.Int64ObservableGauge
}

// NewMetrics создаёт новый экземпляр Metrics.
func NewMetrics(ctx context.Context, res *resource.Resource) (*Metrics, func(), error) {
	var metrics Metrics
	exporter, err := otlpmetricgrpc.New(ctx)
	if err != nil {
		return nil, nil, err
	}
	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(
			exporter,
			sdkmetric.WithInterval(10*time.Second),
		)),
		sdkmetric.WithResource(res),
	)
	otel.SetMeterProvider(meterProvider)
	metrics.meter = otel.Meter("gophprofile")
	metrics.uploadsTotal, err = metrics.meter.Int64Counter("avatars_uploads_total",
		metric.WithDescription("Total number of avatar uploads"),
	)
	if err != nil {
		return nil, nil, err
	}
	metrics.uploadDuration, err = metrics.meter.Float64Histogram("avatars_upload_duration_seconds",
		metric.WithDescription("Avatar upload duration"),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10),
	)
	if err != nil {
		return nil, nil, err
	}
	metrics.storageUsage, err = metrics.meter.Int64UpDownCounter("avatars_storage_bytes",
		metric.WithDescription("Total storage used by avatars"),
		metric.WithUnit("By"),
	)
	if err != nil {
		return nil, nil, err
	}
	metrics.dbConnections, err = metrics.meter.Int64ObservableGauge("db_connections",
		metric.WithDescription("Number of open DB connections"),
	)
	if err != nil {
		return nil, nil, err
	}
	metrics.queueDepth, err = metrics.meter.Int64UpDownCounter("queue_depth",
		metric.WithDescription("Number of pending events in queue"),
	)
	if err != nil {
		return nil, nil, err
	}
	shutdown := func() {
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := meterProvider.Shutdown(shutdownCtx); err != nil {
			otel.Handle(err)
		}
	}
	return &metrics, shutdown, nil
}

func (m *Metrics) ObserveUpload(ctx context.Context, start time.Time, err error) {
	if m == nil {
		return
	}
	status := "success"
	if err != nil {
		status = "error"
	}
	attributes := metric.WithAttributes(attribute.String("status", status))
	if m.uploadsTotal != nil {
		m.uploadsTotal.Add(ctx, 1, attributes)
	}
	if m.uploadDuration != nil {
		m.uploadDuration.Record(ctx, time.Since(start).Seconds(), attributes)
	}
}

func (m *Metrics) ObserveSize(ctx context.Context, deltaBytes int64) {
	if m != nil && m.storageUsage != nil {
		m.storageUsage.Add(ctx, deltaBytes)
	}
}

func (m *Metrics) ObserveQueue(ctx context.Context, delta int64) {
	if m != nil && m.queueDepth != nil {
		m.queueDepth.Add(ctx, delta)
	}
}

func (m *Metrics) ObserveDB(db *sql.DB) error {
	if m == nil || m.meter == nil || m.dbConnections == nil || db == nil {
		return nil
	}
	_, err := m.meter.RegisterCallback(
		func(_ context.Context, o metric.Observer) error {
			o.ObserveInt64(m.dbConnections, int64(db.Stats().OpenConnections))
			return nil
		},
		m.dbConnections,
	)
	return err
}
