package observability_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/danilov-go/gophprofile/internal/observability"
)

func TestNewLogger(t *testing.T) {
	ctx := context.Background()
	res, err := observability.NewResource(ctx)
	require.NoError(t, err)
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
			logger, shutdown, err := observability.NewLogger(ctx, res, tt.level)
			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, logger)
				assert.Nil(t, shutdown)
			} else {
				require.NoError(t, err)
				require.NotNil(t, logger)
				require.NotNil(t, shutdown)
				shutdown()
			}
		})
	}
}
