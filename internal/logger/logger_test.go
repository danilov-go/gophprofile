package logger_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/danilov-go/gophprofile/internal/logger"
)

func TestInitialize(t *testing.T) {
	tests := []struct {
		name    string
		level   string
		wantErr bool
	}{
		{
			name:    "положительный тест",
			level:   "info",
			wantErr: false,
		},
		{
			name:    "Невалидный уровень логирования",
			level:   "unknown",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shutdown, err := logger.Initialize(context.Background(), "avatar-service", tt.level)
			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, shutdown)
			} else {
				require.NoError(t, err)
				require.NotNil(t, shutdown)
				shutdown()
			}
		})
	}
}
