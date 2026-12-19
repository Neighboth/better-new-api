package byog

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewTunnelRequestIDConcurrentUnique(t *testing.T) {
	const workers = 16
	const perWorker = 200
	const total = workers * perWorker

	ids := make(chan string, total)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				ids <- newTunnelRequestID("byog")
			}
		}()
	}
	wg.Wait()
	close(ids)

	seen := make(map[string]struct{}, total)
	for id := range ids {
		seen[id] = struct{}{}
	}
	assert.Len(t, seen, total)
	for id := range seen {
		assert.Contains(t, id, "byog_")
		break
	}
}
