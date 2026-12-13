package model

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPingDBWaitersHaveIndependentDeadlinesAndRecover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		defer pool.Close()
		pool.SetMaxOpenConns(1)
		old := DB
		DB = db
		defer func() { DB = old }()
		conn, err := pool.Conn(t.Context())
		require.NoError(t, err)
		defer conn.Close()

		probe := func(ctx context.Context) <-chan error {
			result := make(chan error, 1)
			go func() { result <- PingDB(ctx) }()
			synctest.Wait()
			return result
		}
		first, cancel := context.WithCancel(t.Context())
		defer cancel()
		leader := probe(first)
		waiting := probe(t.Context())
		short, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		assert.ErrorIs(t, <-probe(short), context.DeadlineExceeded)
		assert.Equal(t, int64(1), pool.Stats().WaitCount, "concurrent checks share a single pool wait")

		cancel()
		assert.ErrorIs(t, <-leader, context.Canceled)
		synctest.Wait()
		assert.Equal(t, int64(2), pool.Stats().WaitCount, "a failed check cannot populate the success cache")
		require.NoError(t, conn.Close())
		require.NoError(t, <-waiting)

		reserved, err := pool.Conn(t.Context())
		require.NoError(t, err)
		defer reserved.Close()
		ctx, done := context.WithTimeout(t.Context(), time.Second)
		defer done()
		assert.NoError(t, PingDB(ctx), "recent success is reusable without another connection")
		<-time.After(10 * time.Second) // synctest virtual time
		ctx, finish := context.WithTimeout(t.Context(), time.Second)
		defer finish()
		assert.ErrorIs(t, PingDB(ctx), context.DeadlineExceeded)
	})
}
