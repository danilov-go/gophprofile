package service

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/danilov-go/gophprofile/internal/metrics"
	"github.com/danilov-go/gophprofile/internal/models"
)

// DeleteByUserID удаляет текущую аватарку пользователя по его ID из базы данных и S3.
func (s *Service) DeleteByUserID(ctx context.Context, userID string) error {
	meta, err := s.storage.GetByUserID(ctx, userID)
	if err != nil {
		return err
	}
	return s.deleteAvatar(ctx, meta, userID)
}

// Delete удаляет аватарку из базы данных и S3.
func (s *Service) Delete(ctx context.Context, id, userID string) error {
	meta, err := s.getAvatar(ctx, id)
	if err != nil {
		return err
	}
	return s.deleteAvatar(ctx, meta, userID)
}

func (s *Service) deleteAvatar(ctx context.Context, meta models.Avatar, actorUserID string) error {
	var err error
	ctx, span := otel.Tracer("gophprofile/service").Start(ctx, "Service.DeleteAvatar",
		trace.WithAttributes(
			attribute.String("avatar.id", meta.ID),
			attribute.String("user.id", meta.UserID),
			attribute.String("actor.user_id", actorUserID),
		),
	)
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
	}()
	if meta.UserID != actorUserID {
		err = models.ErrForbidden
		return err
	}
	s3Keys := make([]string, 0, len(meta.ThumbnailS3Keys)+1)
	s3Keys = append(s3Keys, meta.S3Key)
	for _, thumbKey := range meta.ThumbnailS3Keys {
		if thumbKey != "" {
			s3Keys = append(s3Keys, thumbKey)
		}
	}
	span.SetAttributes(attribute.Int("s3.keys_count", len(s3Keys)))
	if err = s.storage.Delete(ctx, meta.ID, s3Keys); err != nil {
		return err
	}
	metrics.ObserveSize(ctx, meta.UserID, -meta.SizeBytes)
	return nil
}
