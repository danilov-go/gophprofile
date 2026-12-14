// Package publisher реализует фоновую отправку событий из хранилища в брокер сообщений.
package publisher

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/danilov-go/gophprofile/internal/models"
	"github.com/danilov-go/gophprofile/internal/observability"
)

// Storage определяет методы взаимодействия с хранилищем.
type Storage interface {
	GetEvents(ctx context.Context, limit int) ([]models.Event, error)
	UpdateEventStatus(ctx context.Context, id string) error
}

// Producer определяет методы отправки событий в брокер сообщений.
type Producer interface {
	Send(ctx context.Context, key string, eventType models.EventType, eventBytes []byte) error
}

// EventPublisher публикует события из базы данных в Kafka.
type EventPublisher struct {
	storage      Storage
	producer     Producer
	logger       *slog.Logger
	pollInterval time.Duration
	eventLimit   int
	metrics      Metrics
}

// Metrics определяет методы записи метрик очереди событий.
type Metrics interface {
	ObserveQueue(ctx context.Context, delta int64)
}

// NewEventPublisher создает новый экземпляр EventPublisher.
func NewEventPublisher(storage Storage, producer Producer, logger *slog.Logger, interval time.Duration, limit int, m Metrics) *EventPublisher {
	return &EventPublisher{
		storage:      storage,
		producer:     producer,
		logger:       logger,
		pollInterval: interval,
		eventLimit:   limit,
		metrics:      m,
	}
}

// Run запускает цикл отправки событий.
func (p *EventPublisher) Run(ctx context.Context) error {
	ticker := time.NewTicker(p.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			p.Publish(ctx)
		}
	}
}

// Publish читает неотправленные события из хранилища, публикует их в брокер сообщений и обновляет статус отправки.
func (p *EventPublisher) Publish(ctx context.Context) {
	events, err := p.storage.GetEvents(ctx, p.eventLimit)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			p.logger.ErrorContext(ctx, "ошибка чтения событий", "error", err)
		}
		return
	}
	for _, event := range events {
		eventCtx, err := observability.Unmarshal(ctx, event.Payload)
		if err != nil {
			p.logger.ErrorContext(ctx, "ошибка извлечения контекста трассировки из события", "error", err)
		}
		if err := p.producer.Send(eventCtx, event.AvatarID, event.EventType, event.Payload); err != nil {
			if !errors.Is(err, context.Canceled) {
				p.logger.ErrorContext(eventCtx, "ошибка отправки события", "error", err)
			}
			return
		}
		if err := p.storage.UpdateEventStatus(eventCtx, event.ID); err != nil {
			p.logger.ErrorContext(eventCtx, "ошибка обновления статуса события", "error", err)
			return
		}
		p.metrics.ObserveQueue(eventCtx, -1)
	}
}
