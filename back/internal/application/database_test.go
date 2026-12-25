package application

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewDB_InvalidConfiguration(t *testing.T) {
	tests := []struct {
		name       string
		cfg        ConfigDB
		wantErrMsg string
	}{
		{
			name: "Should fail to parse invalid port in DSN",
			cfg: ConfigDB{
				Host:            "localhost",
				Port:            -1,
				User:            "postgres",
				Password:        "password",
				Database:        "klubok_db",
				MaxOpenConns:    10,
				MaxIdleConns:    2,
				ConnMaxLifetime: time.Minute,
			},
			wantErrMsg: "parse config",
		},
		{
			name: "Should fail to create pool with non-positive max conns",
			cfg: ConfigDB{
				Host:            "localhost",
				Port:            5432,
				User:            "postgres",
				Password:        "password",
				Database:        "klubok_db",
				MaxOpenConns:    -1,
				MaxIdleConns:    0,
				ConnMaxLifetime: time.Minute,
			},
			wantErrMsg: "create database connection",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, err := NewDB(t.Context(), tt.cfg)
			require.Error(t, err)
			assert.Nil(t, pool)
			assert.Contains(t, err.Error(), tt.wantErrMsg)
		})
	}
}
