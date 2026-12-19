package byog

import (
	"fmt"
	"sync/atomic"
	"time"
)

var tunnelRequestSequence atomic.Uint64

// newTunnelRequestID returns a correlation ID that stays unique even when
// multiple requests are created in the same clock tick.
func newTunnelRequestID(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UnixNano(), tunnelRequestSequence.Add(1))
}
