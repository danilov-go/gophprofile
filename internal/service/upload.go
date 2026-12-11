package service

import (
	"context"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/danilov-go/gophprofile/internal/metrics"
	"github.com/danilov-go/gophprofile/internal/models"
)

// SaveAvatar загружает аватарку в S3 и сохраняет метаданные в хранилище.
func (s *Service) SaveAvatar(ctx context.Context, imageData []byte, userID, fileName, mimeType string) (models.Avatar, error) {
	ctx, span := otel.Tracer("gophprofile/service").Start(ctx, "Service.SaveAvatar",
		trace.WithAttributes(
			attribute.String("user.id", userID),
			attribute.String("file.mime_type", mimeType),
			attribute.Int("file.size_bytes", len(imageData)),
		),
	)
	start := time.Now()
	var err error
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
		metrics.ObserveUpload(ctx, start, err)
	}()
	if int64(len(imageData)) > models.MaxSize {
		err = models.ErrFileTooLarge
		return models.Avatar{}, err
	}
	ext, ok := models.GetExt(mimeType)
	if !ok {
		err = models.ErrInvalidFormat
		return models.Avatar{}, err
	}
	dimensions, err := s.converter.GetDimensions(imageData)
	if err != nil {
		return models.Avatar{}, err
	}
	now := time.Now().UTC()
	meta := models.Avatar{
		ID:               uuid.NewString(),
		UserID:           userID,
		FileName:         fileName,
		MimeType:         mimeType,
		SizeBytes:        int64(len(imageData)),
		Dimensions:       dimensions,
		ProcessingStatus: models.StatusProcessing,
		UploadStatus:     models.UploadStatusUploaded,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	meta.GenerateS3Key(ext)
	span.SetAttributes(attribute.String("avatar.id", meta.ID))
	if err = s.s3.Upload(ctx, meta.S3Key, imageData); err != nil {
		return models.Avatar{}, err
	}
	if err = s.storage.Save(ctx, meta); err != nil {
		if delErr := s.s3.Delete(context.WithoutCancel(ctx), meta.S3Key); delErr != nil {
			span.RecordError(delErr, trace.WithAttributes(
				attribute.String("rollback.operation", "s3.Delete"),
				attribute.String("s3.key", meta.S3Key),
			))
		}
		return models.Avatar{}, err
	}
	metrics.ObserveSize(ctx, userID, meta.SizeBytes)
	return meta, nil
}
