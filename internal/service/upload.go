package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/danilov-go/gophprofile/internal/metrics"
	"github.com/danilov-go/gophprofile/internal/models"
)

// SaveAvatar загружает аватарку в S3 и сохраняет метаданные в хранилище.
func (s *Service) SaveAvatar(ctx context.Context, imageData []byte, userID, fileName, mimeType string) (models.Avatar, error) {
	start := time.Now()
	var err error
	defer func() {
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
	if err = s.s3.Upload(ctx, meta.S3Key, imageData); err != nil {
		return models.Avatar{}, err
	}
	if err = s.storage.Save(ctx, meta); err != nil {
		_ = s.s3.Delete(context.WithoutCancel(ctx), meta.S3Key)
		return models.Avatar{}, err
	}
	metrics.ObserveSize(ctx, userID, meta.SizeBytes)
	return meta, nil
}
