package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/IBM/sarama"
	"github.com/dnwe/otelsarama"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/danilov-go/gophprofile/internal/models"
)

func (w *Worker) Setup(_ sarama.ConsumerGroupSession) error {
	return nil
}

func (w *Worker) Cleanup(_ sarama.ConsumerGroupSession) error {
	return nil
}

func (w *Worker) ConsumeClaim(session sarama.ConsumerGroupSession, claim sarama.ConsumerGroupClaim) error {
	ctx := session.Context()
	tracer := otel.Tracer("gophprofile/worker")
	for {
		select {
		case message, ok := <-claim.Messages():
			if !ok {
				return nil
			}
			carrier := otelsarama.NewConsumerMessageCarrier(message)
			msgCtx := otel.GetTextMapPropagator().Extract(ctx, carrier)
			action := getAction(message.Headers)
			msgCtx, span := tracer.Start(msgCtx, "Kafka.Consume",
				trace.WithSpanKind(trace.SpanKindConsumer),
				trace.WithAttributes(
					attribute.String("messaging.system", "kafka"),
					attribute.String("messaging.destination.name", message.Topic),
					attribute.String("event.action", string(action)),
					attribute.String("event.key", string(message.Key)),
				),
			)
			var err error
			switch action {
			case models.EventTypeUpload:
				var event models.AvatarUploadEvent
				if err = json.Unmarshal(message.Value, &event); err == nil {
					err = w.retry(msgCtx, func() error {
						return w.HandleUploadEvent(msgCtx, event)
					})
				}
			case models.EventTypeDelete:
				var event models.AvatarDeleteEvent
				if err = json.Unmarshal(message.Value, &event); err == nil {
					err = w.retry(msgCtx, func() error {
						return w.HandleDeleteEvent(msgCtx, event)
					})
				}
			default:
				err = fmt.Errorf("неизвестный тип события: %s", action)
			}
			if err != nil {
				if errors.Is(err, context.Canceled) || ctx.Err() != nil {
					span.End()
					return nil
				}
				span.RecordError(err)
				span.SetStatus(codes.Error, err.Error())
				w.logger.WarnContext(msgCtx, "ошибка обработки события, отправка в DLQ",
					"action", action,
					"key", string(message.Key),
					"error", err,
				)
				if dlq := w.producer.SendToDLQ(msgCtx, message, err); dlq != nil {
					w.logger.ErrorContext(msgCtx, "ошибка отправки в DLQ", "error", dlq)
					span.End()
					return dlq
				}
			}
			span.End()
			session.MarkMessage(message, "")
		case <-ctx.Done():
			return nil
		}
	}
}

func getAction(headers []*sarama.RecordHeader) models.EventType {
	for _, h := range headers {
		if string(h.Key) == models.EventTypeHeader {
			return models.EventType(h.Value)
		}
	}
	return ""
}
