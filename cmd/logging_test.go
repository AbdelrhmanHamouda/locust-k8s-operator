package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"
)

func TestColouredEncoders(t *testing.T) {
	encoder := zapcore.NewMapObjectEncoder()
	require.NoError(t, encoder.AddArray("log", zapcore.ArrayMarshalerFunc(func(line zapcore.ArrayEncoder) error {
		greenTimeEncoder(time.Date(2026, 2, 10, 14, 30, 0, 0, time.UTC), line)
		yellowNameEncoder("setup", line)
		return nil
	})))

	assert.Equal(t, []any{
		"\x1b[32m2026-02-10T14:30:00.000Z\x1b[0m",
		"\x1b[33msetup\x1b[0m",
	}, encoder.Fields["log"])
}
