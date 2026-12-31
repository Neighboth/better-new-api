package service

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWebpageRenderBrokerCancellationClosesIdleWorkerPipe(t *testing.T) {
	input, writer := io.Pipe()
	t.Cleanup(func() { input.Close(); writer.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	broker := &webpageResourceBroker{}
	go func() { _, err := broker.serve(ctx, input, io.Discard); done <- err }()
	cancel()
	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Error("cancelled broker kept waiting for worker output")
	}
}

func TestWebpageRenderBrokerCancellationClosesBlockedWorkerResponse(t *testing.T) {
	input, writer := io.Pipe()
	reader, output := io.Pipe()
	t.Cleanup(func() { input.Close(); writer.Close(); reader.Close(); output.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	broker := &webpageResourceBroker{}
	go func() { _, err := broker.serve(ctx, input, output); done <- err }()
	_, err := io.WriteString(writer, "{\"type\":\"request\",\"id\":1,\"url\":\"file:///private\"}\n")
	require.NoError(t, err)
	cancel()
	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Error("cancelled broker kept writing to an abandoned worker")
	}
}
