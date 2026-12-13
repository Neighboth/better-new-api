package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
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
	// OutputBudget is shared by all choices. Zero means no output constraint.
	OutputBudget int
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
	return ReplaceModelWindows(nil, userID, rules, input, output, 1, now)
}

// Async providers expose no reliable pre-submit token counts. Reserve each
// enabled dimension independently until the terminal status CAS reconciles it.
func ReserveTaskWindows(previous *ModelWindowHold, userID int, rules []setting.ModelWindowRule, now int64) (*ModelWindowHold, error) {
	return reserveWindows(previous, userID, rules, 0, 0, 1, now, true)
}

func (h *ModelWindowHold) Snapshot() []ModelWindow {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.entries)
}

// ReplaceModelWindows atomically exchanges the previous attempt for the union
// of requested and serving rules. A failed exchange leaves the old hold valid.
func ReplaceModelWindows(previous *ModelWindowHold, userID int, rules []setting.ModelWindowRule, input, output, choices int, now int64) (*ModelWindowHold, error) {
	return reserveWindows(previous, userID, rules, input, output, choices, now, false)
}

func reserveWindows(previous *ModelWindowHold, userID int, rules []setting.ModelWindowRule, input, output, choices int, now int64, async bool) (*ModelWindowHold, error) {
	if len(rules) == 0 && previous == nil {
		return nil, nil
	}
	if userID <= 0 || choices < 1 || min(input, output) < 0 || max(input, output, choices) > math.MaxInt32 || output > math.MaxInt32/choices {
		return nil, errors.New("invalid model quota reservation")
	}
	if previous != nil {
		previous.mu.Lock()
		defer previous.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hold := &ModelWindowHold{}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the union in one order even for simultaneous A→B and B→A
		// fallbacks. A previous-only rule is refunded and then dropped.
		var old map[string]ModelWindow
		if previous != nil {
			old = make(map[string]ModelWindow, len(previous.entries))
			rules = slices.Clone(rules)
			for _, held := range previous.entries {
				if held.UserID != userID {
					return errors.New("model quota owner mismatch")
				}
				old[held.RuleID] = held
				if !slices.ContainsFunc(rules, func(r setting.ModelWindowRule) bool { return r.ID == held.RuleID }) {
					rules = append(rules, setting.ModelWindowRule{ID: held.RuleID})
				}
			}
			slices.SortFunc(rules, func(a, b setting.ModelWindowRule) int { return strings.Compare(a.ID, b.ID) })
		}
		var blocked *WindowLimitError
		rows := make([]ModelWindow, 0, len(rules))
		delta := WindowUsage{Input: int64(input), Output: int64(output * choices)}
		// Lock before computing the tightest remaining allowance. An omitted
		// cap must still leave room for at least one token per choice.
		minimum := delta
		if output == 0 {
			minimum.Output = int64(choices)
		}
		minimum.Total = minimum.Input + minimum.Output
		budget := int64(math.MaxInt32)
		limited := false
		for _, rule := range rules {
			if held, ok := old[rule.ID]; ok {
				if err := settleModelWindows(tx, []ModelWindow{held}, false, nil); err != nil {
					return err
				}
				if rule.Seconds == 0 {
					continue
				}
			}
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
			if rule.Output > 0 {
				limited = true
				budget = min(budget, rule.Output-row.Output)
			}
			if rule.Total > 0 {
				limited = true
				budget = min(budget, rule.Total-row.Total-delta.Input)
			}
			if hit := row.check(rule.WindowLimits, minimum, now); hit != nil {
				if blocked == nil || hit.RetryAfter > blocked.RetryAfter {
					blocked = hit
				}
			}
			entry := ModelWindow{UserID: userID, RuleID: row.RuleID, ResetAt: row.ResetAt, Requests: 1}
			if async {
				entry.WindowUsage = WindowUsage{Input: max(0, rule.Input-row.Input), Output: max(0, rule.Output-row.Output), Total: max(0, rule.Total-row.Total)}
			}
			hold.entries = append(hold.entries, entry)
			rows = append(rows, row)
		}
		if blocked != nil {
			return blocked
		}
		if limited && !async {
			if output == 0 {
				delta.Output = budget
			}
			hold.OutputBudget = int(delta.Output)
		}
		delta.Total = delta.Input + delta.Output
		for i, row := range rows {
			if async {
				delta = hold.entries[i].WindowUsage
			} else {
				hold.entries[i].WindowUsage = delta
			}
			row.Requests++
			row.Input += delta.Input
			row.Output += delta.Output
			row.Total += delta.Total
			if err := tx.Model(&row).Select("ResetAt", "Requests", "Input", "Output", "Total").Updates(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if previous != nil {
		previous.entries = nil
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
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return settleModelWindows(tx, h.entries, success, usage)
	})
	if err == nil {
		h.entries = nil
	}
	return err
}

func settleModelWindows(tx *gorm.DB, entries []ModelWindow, success bool, usage *WindowUsage) error {
	for _, held := range entries {
		actual := WindowUsage{}
		if success {
			// Zero and missing dimensions are indistinguishable on the provider
			// DTO. Never turn a partial result into a refund for unknown usage.
			actual = held.WindowUsage
			if usage == nil {
				continue
			}
			input := min(math.MaxInt32, max(usage.Input, 0))
			output := min(math.MaxInt32, max(usage.Output, 0))
			if input > 0 {
				actual.Input = input
			}
			if output > 0 {
				actual.Output = output
			}
			if usage.Total > 0 || input > 0 && output > 0 {
				actual.Total = max(input+output, min(math.MaxInt32, usage.Total))
			} else {
				actual.Total = max(held.Total, actual.Input, actual.Output)
			}
		}
		updates := map[string]any{
			"input":  gorm.Expr("input + ?", actual.Input-held.Input),
			"output": gorm.Expr("output + ?", actual.Output-held.Output),
			"total":  gorm.Expr("total + ?", actual.Total-held.Total),
		}
		if !success && held.Requests > 0 {
			updates["requests"] = gorm.Expr("requests - ?", held.Requests)
		}
		if err := tx.Model(&held).Where("reset_at = ?", held.ResetAt).Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}
