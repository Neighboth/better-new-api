package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// One row per account and selector, reused when the UTC fixed window rolls over.
type ModelWindow struct {
	UserID      int    `gorm:"primaryKey;autoIncrement:false"`
	RuleID      string `gorm:"primaryKey;size:64"`
	ResetAt     int64  `gorm:"type:bigint"`
	Requests    int64  `gorm:"type:bigint"`
	WindowUsage `gorm:"embedded"`
}

type WindowUsage struct {
	Input  int64 `gorm:"type:bigint"`
	Output int64 `gorm:"type:bigint"`
	Total  int64 `gorm:"type:bigint"`
}

type WindowLimitError struct {
	Dimension                  string
	Limit, Seconds, RetryAfter int64
}

func (e *WindowLimitError) Error() string {
	return fmt.Sprintf("Model quota exceeded: %d %s per %d seconds. Retry after %d seconds or reduce the requested tokens.", e.Limit, e.Dimension, e.Seconds, e.RetryAfter)
}

type ModelWindowHold struct {
	mu      sync.Mutex
	entries []ModelWindow
}

func (w ModelWindow) check(l setting.WindowLimits, delta WindowUsage, now int64) *WindowLimitError {
	for _, d := range []struct {
		name              string
		limit, used, cost int64
	}{
		{"requests", l.Requests, w.Requests, 1},
		{"input tokens", l.Input, w.Input, delta.Input},
		{"output tokens", l.Output, w.Output, delta.Output},
		{"total tokens", l.Total, w.Total, delta.Total},
	} {
		if d.limit > 0 && (d.used >= d.limit || d.cost > d.limit-d.used) {
			return &WindowLimitError{d.name, d.limit, l.Seconds, w.ResetAt - now}
		}
	}
	return nil
}

// Rules are ordered by stable ID before locking. No partial debits on rejection.
func ReserveModelWindows(userID int, rules []setting.ModelWindowRule, input, output int, now int64) (*ModelWindowHold, error) {
	if len(rules) == 0 {
		return nil, nil
	}
	if userID <= 0 || min(input, output) < 0 || max(input, output) > math.MaxInt32 {
		return nil, errors.New("invalid model quota reservation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hold := &ModelWindowHold{}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var blocked *WindowLimitError
		for _, rule := range rules {
			reset := now - now%rule.Seconds + rule.Seconds
			row := ModelWindow{UserID: userID, RuleID: rule.ID, ResetAt: reset}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
			if err := lockForUpdate(tx).First(&row).Error; err != nil {
				return err
			}
			if row.ResetAt <= now {
				row = ModelWindow{UserID: userID, RuleID: rule.ID, ResetAt: reset}
			}
			delta := WindowUsage{Input: int64(input), Output: int64(output)}
			// An omitted cap must not allow concurrent requests to each spend
			// the entire remaining output allowance.
			if output == 0 && (rule.Output > 0 || rule.Total > 0) {
				delta.Output = math.MaxInt32
				if rule.Output > 0 {
					delta.Output = min(delta.Output, max(0, rule.Output-row.Output))
				}
				if rule.Total > 0 {
					delta.Output = min(delta.Output, max(0, rule.Total-row.Total-delta.Input))
				}
			}
			delta.Total = delta.Input + delta.Output
			if hit := row.check(rule.WindowLimits, delta, now); hit != nil {
				if blocked == nil || hit.RetryAfter > blocked.RetryAfter {
					blocked = hit
				}
				continue
			}
			hold.entries = append(hold.entries, ModelWindow{UserID: userID, RuleID: rule.ID, ResetAt: row.ResetAt, Requests: 1, WindowUsage: delta})
			row.Requests++
			row.Input += delta.Input
			row.Output += delta.Output
			row.Total += delta.Total
			if err := tx.Model(&row).Select("ResetAt", "Requests", "Input", "Output", "Total").Updates(&row).Error; err != nil {
				return err
			}
		}
		if blocked != nil {
			return blocked
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return hold, nil
}

// Finish is independent of the request context: client cancellation must not
// strand a hold. Never refund an expired reservation into a newer window.
func (h *ModelWindowHold) Finish(success bool, usage *WindowUsage) error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.entries) == 0 || (success && usage == nil) {
		h.entries = nil
		return nil
	}
	actual := WindowUsage{}
	if success {
		actual.Input = min(math.MaxInt32, max(0, usage.Input))
		actual.Output = min(math.MaxInt32, max(0, usage.Output))
		actual.Total = max(actual.Input+actual.Output, min(math.MaxInt32, usage.Total))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, held := range h.entries {
			updates := map[string]any{
				"input":  gorm.Expr("input + ?", actual.Input-held.Input),
				"output": gorm.Expr("output + ?", actual.Output-held.Output),
				"total":  gorm.Expr("total + ?", actual.Total-held.Total),
			}
			if !success {
				updates["requests"] = gorm.Expr("requests - 1")
			}
			if err := tx.Model(&held).Where("reset_at = ?", held.ResetAt).Updates(updates).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		h.entries = nil
	}
	return err
}
