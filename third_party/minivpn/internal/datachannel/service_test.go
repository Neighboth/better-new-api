package datachannel

import (
	"testing"
	"time"

	"github.com/apex/log"
	"github.com/ooni/minivpn/internal/model"
	"github.com/ooni/minivpn/internal/session"
	"github.com/ooni/minivpn/internal/workers"
	"github.com/ooni/minivpn/pkg/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMoveUpWorkerFiltersOnlyOpenVPNKeepalive(t *testing.T) {
	logger := &log.Logger{Level: log.FatalLevel}
	cipher, err := newDataCipherFromCipherSuite("AES-128-GCM")
	require.NoError(t, err)
	// Isolate packet dispatch from cryptography: the decoder returns the
	// supplied plaintext after the normal read/decompression path.
	dc := &DataChannel{
		options: &config.OpenVPNOptions{},
		state:   &dataChannelState{dataCipher: cipher},
		log:     logger,
		decodeFn: func(_ model.Logger, b []byte, _ *session.Manager, _ *dataChannelState) (*encryptedData, error) {
			return &encryptedData{ciphertext: b}, nil
		},
		decryptFn: func(_ []byte, data *encryptedData) ([]byte, error) {
			return data.ciphertext, nil
		},
	}
	input := make(chan *model.Packet, 3)
	output := make(chan []byte, 3)
	manager := workers.NewManager(logger)
	ws := &workersState{dataChannel: dc, muxerToData: input, dataToTUN: output, logger: logger, workersManager: manager}
	manager.StartWorker(ws.moveUpWorker)
	t.Cleanup(func() {
		manager.StartShutdown()
		manager.WaitWorkersShutdown()
	})

	ping := []byte{0x2a, 0x18, 0x7b, 0xf3, 0x64, 0x1e, 0xb4, 0xcb, 0x07, 0xed, 0x2d, 0x0a, 0x98, 0x1f, 0xc7, 0x48}
	data := []byte("sixteen-byte-msg")
	marker := []byte("following data packet")
	for _, payload := range [][]byte{ping, data, marker} {
		input <- model.NewPacket(model.P_DATA_V1, 0, payload)
	}
	for _, expected := range [][]byte{data, marker} {
		select {
		case actual := <-output:
			assert.Equal(t, expected, actual)
		case <-time.After(5 * time.Second):
			t.Fatal("data channel did not forward a non-keepalive packet")
		}
	}
	assert.Empty(t, output, "keepalive must not reach the tunnel interface")
}
