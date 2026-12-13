package model

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TEST_*_DSN must point to disposable test databases. Only the parent migrates.
func windowTestDatabase(t *testing.T, name, file string) *gorm.DB {
	t.Helper()
	var dialect gorm.Dialector
	kind := common.DatabaseTypeSQLite
	switch name {
	case "sqlite":
		dialect = sqlite.Open(file + "?_pragma=busy_timeout(5000)")
	case "mysql":
		kind = common.DatabaseTypeMySQL
		dialect = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
	case "postgres":
		kind = common.DatabaseTypePostgreSQL
		dialect = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
	default:
		t.Fatal("unknown test dialect")
	}
	db, err := gorm.Open(dialect, &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	previousDB, previousKind := DB, common.MainDatabaseType()
	DB = db
	common.SetMainDatabaseType(kind)
	t.Cleanup(func() {
		DB = previousDB
		common.SetMainDatabaseType(previousKind)
		require.NoError(t, pool.Close())
	})
	return db
}

func TestModelWindowAcrossProcesses(t *testing.T) {
	if name := os.Getenv("WINDOW_TEST_CHILD"); name != "" {
		windowTestDatabase(t, name, os.Getenv("WINDOW_TEST_FILE"))
		rules, err := setting.ParseModelWindows(os.Getenv("WINDOW_TEST_RULES"))
		require.NoError(t, err)
		fmt.Println("ready")
		_, err = io.ReadFull(os.Stdin, make([]byte, 1))
		require.NoError(t, err)
		hold, err := ReserveModelWindows(1, rules, 2, 3, 61)
		if err != nil {
			var hit *WindowLimitError
			require.ErrorAs(t, err, &hit)
			assert.EqualValues(t, 359, hit.RetryAfter)
			fmt.Println("blocked")
			return
		}
		require.NoError(t, hold.Finish(true, &WindowUsage{Input: 2, Output: 3, Total: 5}))
		fmt.Println("accepted")
		return
	}
	for _, name := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(name, func(t *testing.T) {
			if name != "sqlite" {
				key := "TEST_" + strings.ToUpper(name) + "_DSN"
				if strings.TrimSpace(os.Getenv(key)) == "" {
					t.Skip(key + " not configured")
				}
			}
			file := filepath.Join(t.TempDir(), "windows.db")
			db := windowTestDatabase(t, name, file)
			require.NoError(t, db.AutoMigrate(&ModelWindow{}, &Task{}))
			group := "fixture-" + common.GetRandomString(16)
			raw := fmt.Sprintf(`[{"group":%q,"models":["chat"],"seconds":60,"requests":1},{"group":%q,"regex":"^chat","seconds":420,"total":5}]`, group, group)
			rules, err := setting.ParseModelWindows(raw)
			require.NoError(t, err)
			ids := []string{rules[0].ID, rules[1].ID}
			t.Cleanup(func() {
				require.NoError(t, db.Where("user_id = ? AND rule_id IN ?", 1, ids).Delete(&ModelWindow{}).Error)
			})

			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			exe, err := os.Executable()
			require.NoError(t, err)
			var gates []io.WriteCloser
			results := make(chan string, 2)
			for range 2 {
				cmd := exec.CommandContext(ctx, exe, "-test.run=^TestModelWindowAcrossProcesses$")
				cmd.Env = append(os.Environ(), "WINDOW_TEST_CHILD="+name, "WINDOW_TEST_FILE="+file, "WINDOW_TEST_RULES="+raw)
				stdin, err := cmd.StdinPipe()
				require.NoError(t, err)
				gates = append(gates, stdin)
				stdout, err := cmd.StdoutPipe()
				require.NoError(t, err)
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				require.NoError(t, cmd.Start())
				scanner := bufio.NewScanner(stdout)
				for scanner.Scan() && scanner.Text() != "ready" {
				}
				if scanner.Text() != "ready" {
					t.Fatalf("child startup: %v %s", cmd.Wait(), stderr.String())
				}
				go func() {
					var output []string
					for scanner.Scan() {
						output = append(output, scanner.Text())
					}
					if err := cmd.Wait(); err != nil || scanner.Err() != nil || len(output) == 0 {
						results <- fmt.Sprintf("child failed: %v %v %v %s", err, scanner.Err(), output, stderr.String())
						return
					}
					results <- output[0]
				}()
			}
			for _, gate := range gates {
				_, err = gate.Write([]byte{1})
				require.NoError(t, err)
				require.NoError(t, gate.Close())
			}
			require.ElementsMatch(t, []string{"accepted", "blocked"}, []string{<-results, <-results})
			var rows []ModelWindow
			require.NoError(t, db.Where("user_id = ? AND rule_id IN ?", 1, ids).Find(&rows).Error)
			require.Len(t, rows, 2)
			for _, row := range rows {
				assert.EqualValues(t, 1, row.Requests)
				assert.Equal(t, WindowUsage{Input: 2, Output: 3, Total: 5}, row.WindowUsage)
			}

			// Advance both windows, refund a refused relay, then reload a task
			// twice. Only one terminal poll may release the unused reservation.
			hold, err := ReserveModelWindows(1, rules, 1, 4, 420)
			require.NoError(t, err)
			require.NoError(t, hold.Finish(false, nil))
			hold, err = ReserveTaskWindows(nil, 1, rules, 421)
			require.NoError(t, err)
			task := Task{UserId: 1, TaskID: group, Status: TaskStatusInProgress, PrivateData: TaskPrivateData{ModelWindows: hold.Snapshot()}}
			require.NoError(t, task.Insert())
			t.Cleanup(func() { require.NoError(t, db.Delete(&task).Error) })
			var first, stale Task
			require.NoError(t, db.First(&first, task.ID).Error)
			require.NoError(t, db.First(&stale, task.ID).Error)
			for _, poll := range []*Task{&first, &stale} {
				poll.Status = TaskStatusSuccess
				poll.WindowUsage = &WindowUsage{Input: 1, Output: 2, Total: 3}
				won, err := poll.UpdateWithStatus(TaskStatusInProgress)
				require.NoError(t, err)
				assert.Equal(t, poll == &first, won)
			}
			require.NoError(t, db.Where("user_id = ? AND rule_id IN ?", 1, ids).Find(&rows).Error)
			require.Len(t, rows, 2)
			for _, row := range rows {
				assert.EqualValues(t, 1, row.Requests)
				assert.Equal(t, WindowUsage{Input: 1, Output: 2, Total: 3}, row.WindowUsage)
			}
		})
	}
}
