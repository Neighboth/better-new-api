package service

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"sort"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// StartStallCapture handles an operator signal independently of HTTP, auth,
// configuration locks and SQL connection availability. No listener is opened.
func StartStallCapture(dir string) (func(), error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("stall capture requires an absolute directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if !privateCaptureRoot(root) {
		root.Close()
		return nil, errors.New("stall directory must be private and service-owned")
	}
	mainPool, err := model.DB.DB()
	if err != nil {
		root.Close()
		return nil, err
	}
	pools := map[string]*sql.DB{"main": mainPool}
	if model.LOG_DB != nil {
		if logPool, err := model.LOG_DB.DB(); err == nil && logPool != mainPool {
			pools["log"] = logPool
		}
	}
	prefix := "stall-" + common.GetUUID()
	requests := make(chan os.Signal, 1)
	signal.Notify(requests, syscall.SIGUSR1)
	go func() {
		defer root.Close()
		var last time.Time
		slot := 0
		for range requests {
			if time.Since(last) < 5*time.Second {
				continue
			}
			last = time.Now()
			name := fmt.Sprintf("%s-%d.json", prefix, slot)
			if err := writeStallSnapshot(root, name, pools); err != nil {
				common.SysError("stall snapshot unavailable; check the private directory and disk space")
				continue
			}
			slot = (slot + 1) % 4
		}
	}()
	return func() {
		signal.Stop(requests)
		close(requests)
	}, nil
}

func privateCaptureRoot(root *os.Root) bool {
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm() != 0o700 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid()
}

type stallStack struct {
	Count  int      `json:"count"`
	Frames []string `json:"frames"`
}

// Group by program counters in memory. Only emit symbol names, never raw
// stacks, arguments, profile labels, instruction addresses or source paths.
func stallStacks() ([]stallStack, bool) {
	const maxRecords = 4096
	if runtime.NumGoroutine() > maxRecords {
		return nil, true
	}
	records := make([]runtime.StackRecord, maxRecords)
	n, ok := runtime.GoroutineProfile(records)
	if !ok {
		return nil, true
	}
	counts := make(map[runtime.StackRecord]int)
	for _, record := range records[:n] {
		counts[record]++
	}
	unique := records[:0]
	for record := range counts {
		unique = append(unique, record)
	}
	sort.Slice(unique, func(i, j int) bool { return counts[unique[i]] > counts[unique[j]] })
	var stacks []stallStack
	for _, record := range unique[:min(len(unique), 64)] {
		stack := stallStack{Count: counts[record]}
		frames := runtime.CallersFrames(record.Stack())
		for len(stack.Frames) < 32 {
			frame, more := frames.Next()
			if frame.Function != "" {
				stack.Frames = append(stack.Frames, frame.Function)
			}
			if !more {
				break
			}
		}
		stacks = append(stacks, stack)
	}
	return stacks, len(unique) > len(stacks)
}

func writeStallSnapshot(root *os.Root, name string, pools map[string]*sql.DB) error {
	if !privateCaptureRoot(root) {
		return os.ErrPermission
	}
	poolStats := make(map[string]any)
	for key, pool := range pools {
		s := pool.Stats()
		poolStats[key] = map[string]any{
			"max_open": s.MaxOpenConnections, "open": s.OpenConnections,
			"in_use": s.InUse, "idle": s.Idle, "wait_count": s.WaitCount,
			"wait_ms": s.WaitDuration.Milliseconds(),
		}
	}
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(samples)
	report := map[string]any{
		"utc": time.Now().UTC(), "pid": os.Getpid(), "goroutines": runtime.NumGoroutine(),
		"heap_bytes": samples[0].Value.Uint64(), "gc_cycles": samples[1].Value.Uint64(),
		"pools": poolStats,
	}
	report["stacks"], report["stack_groups_omitted"] = stallStacks()
	data, err := common.Marshal(report)
	if err != nil {
		return err
	}
	tmp := name + ".part"
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return root.Rename(tmp, name)
}
