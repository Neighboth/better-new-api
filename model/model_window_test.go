package model

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupModelWindows(t *testing.T, raw string) {
	t.Helper()
	oldDB, oldOptions := DB, common.OptionMap
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&Option{}, &ModelWindow{}))
	DB, common.OptionMap = db, make(map[string]string)
	t.Cleanup(func() {
		DB, common.OptionMap = oldDB, oldOptions
		require.NoError(t, setting.SetModelWindows(`[]`))
		_ = pool.Close()
	})
	require.NoError(t, UpdateOption("ModelWindowRules", raw))
}

func TestModelWindowOptionRejectsInvalidBulkBeforeWriting(t *testing.T) {
	const valid = `[{"group":"free","regex":"^chat-","seconds":60,"requests":1}]`
	setupModelWindows(t, valid)
	for _, raw := range []string{`null`, `[{"group":"free","regex":"(","seconds":30,"requests":1}]`, `[{"group":"free","models":["a"],"seconds":0,"requests":1}]`, `[{"group":"free","models":["a"],"seconds":60,"input":-1}]`, `[{"group":"free","models":["a"],"seconds":60}]`} {
		require.Error(t, UpdateOptionsBulk(map[string]string{"ModelWindowRules": raw}))
	}
	var stored Option
	require.NoError(t, DB.First(&stored).Error)
	assert.Equal(t, valid, stored.Value)
	assert.Len(t, setting.ModelWindowsFor("free", "chat-a"), 1)
	assert.Empty(t, setting.ModelWindowsFor("paid", "chat-a"))
}

func TestModelWindowMultipleRulesRejectAtomicallyAndWaitForLastReset(t *testing.T) {
	setupModelWindows(t, `[{"group":"free","models":["a","b"],"seconds":60,"requests":2},{"group":"free","regex":"^a$","seconds":3600,"requests":1}]`)
	a, b := setting.ModelWindowsFor("free", "a"), setting.ModelWindowsFor("free", "b")
	hold, err := ReserveModelWindows(1, a, 0, 0, 3610)
	require.NoError(t, err)
	require.NoError(t, hold.Finish(true, nil))
	_, err = ReserveModelWindows(1, a, 0, 0, 3611)
	var hit *WindowLimitError
	require.ErrorAs(t, err, &hit)
	assert.Equal(t, int64(3589), hit.RetryAfter)
	_, err = ReserveModelWindows(1, b, 0, 0, 3612)
	require.NoError(t, err, "rejected request must not spend the short window")
	_, err = ReserveModelWindows(1, a, 0, 0, 3613)
	require.ErrorAs(t, err, &hit)
	assert.Equal(t, int64(3587), hit.RetryAfter)
	_, err = ReserveModelWindows(2, a, 0, 0, 3613)
	require.NoError(t, err)
}

func TestModelWindowConcurrentReserveSettleRefundAndLateCompletion(t *testing.T) {
	setupModelWindows(t, `[{"group":"free","models":["a"],"seconds":60,"requests":3,"input":10,"output":7,"total":12}]`)
	rules := setting.ModelWindowsFor("free", "a")
	var wg sync.WaitGroup
	winners := make(chan *ModelWindowHold, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hold, err := ReserveModelWindows(1, rules, 2, 5, 62)
			if err == nil {
				winners <- hold
				return
			}
			var hit *WindowLimitError
			assert.ErrorAs(t, err, &hit)
		}()
	}
	wg.Wait()
	require.Len(t, winners, 1)
	hold := <-winners
	require.NoError(t, hold.Finish(true, &WindowUsage{Input: 3, Output: 2, Total: 5}))
	require.NoError(t, hold.Finish(false, nil))
	for _, pair := range [][2]int{{8, 1}, {1, 6}, {4, 4}} {
		_, err := ReserveModelWindows(1, rules, pair[0], pair[1], 63)
		var hit *WindowLimitError
		require.ErrorAs(t, err, &hit)
	}
	failed, err := ReserveModelWindows(1, rules, 2, 5, 64)
	require.NoError(t, err)
	require.NoError(t, failed.Finish(false, nil))
	late, err := ReserveModelWindows(1, rules, 2, 5, 65)
	require.NoError(t, err)
	_, err = ReserveModelWindows(1, rules, 1, 7, 120)
	require.NoError(t, err)
	require.NoError(t, late.Finish(false, nil))
	_, err = ReserveModelWindows(1, rules, 1, 1, 121)
	require.Error(t, err)
}

func TestModelWindowUnknownUsageDoesNotReleaseMissingDimensions(t *testing.T) {
	setupModelWindows(t, `[{"group":"free","models":["a"],"seconds":60,"input":10,"output":7,"total":12}]`)
	rules := setting.ModelWindowsFor("free", "a")
	for i, usage := range []*WindowUsage{nil, {}, {Input: 3}, {Total: 9}, {Output: -1}} {
		hold, err := ReserveModelWindows(i+1, rules, 3, 7, 61)
		require.NoError(t, err)
		require.NoError(t, hold.Finish(true, usage))
		_, err = ReserveModelWindows(i+1, rules, 1, 1, 62)
		var hit *WindowLimitError
		assert.ErrorAs(t, err, &hit, "usage %+v", usage)
	}
}

func TestModelWindowTaskCASRollsBackOnBadReservationAndIgnoresLaterWindow(t *testing.T) {
	setupModelWindows(t, `[{"group":"free","models":["a"],"seconds":60,"input":5,"total":9}]`)
	require.NoError(t, DB.AutoMigrate(&Task{}))
	rules := setting.ModelWindowsFor("free", "a")
	hold, err := ReserveTaskWindows(nil, 1, rules, 61)
	require.NoError(t, err)
	task := Task{UserId: 1, TaskID: "job", Status: TaskStatusInProgress, PrivateData: TaskPrivateData{ModelWindows: hold.Snapshot()}}
	require.NoError(t, task.Insert())
	task.Status = TaskStatusFailure
	task.PrivateData.ModelWindows[0].UserID = 2
	won, err := task.UpdateWithStatus(TaskStatusInProgress)
	require.Error(t, err)
	require.False(t, won)
	var persisted Task
	require.NoError(t, DB.First(&persisted, task.ID).Error)
	require.EqualValues(t, TaskStatusInProgress, persisted.Status)
	require.Equal(t, hold.Snapshot(), persisted.PrivateData.ModelWindows)
	_, err = ReserveModelWindows(1, rules, 2, 3, 120)
	require.NoError(t, err)
	persisted.Status = TaskStatusFailure
	won, err = persisted.UpdateWithStatus(TaskStatusInProgress)
	require.NoError(t, err)
	require.True(t, won)
	var row ModelWindow
	require.NoError(t, DB.First(&row).Error)
	assert.EqualValues(t, 1, row.Requests)
	assert.Equal(t, WindowUsage{Input: 2, Output: 3, Total: 5}, row.WindowUsage)
}
