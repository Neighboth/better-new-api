package service

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// ---------------------------------------------------------------------------
// FundingSource - 资金来源接口（钱包 or 订阅）
// ---------------------------------------------------------------------------

// FundingSource 抽象了预扣费的资金来源。
type FundingSource interface {
	// Source 返回资金来源标识："wallet" 或 "subscription"
	Source() string
	// PreConsume 从该资金来源预扣 amount 额度
	PreConsume(amount int) error
	// Settle 根据差额调整资金来源（正数补扣，负数退还）
	Settle(delta int) error
	// Refund 退还所有预扣费
	Refund() error
}

// FreeInternalFunding is a zero-cost funding source used exclusively by
// authenticated in-process system flows such as Live Support AI replies so
// neither guests nor logged-in users are ever charged.
type FreeInternalFunding struct{}

func (FreeInternalFunding) Source() string      { return "internal_free" }
func (FreeInternalFunding) PreConsume(int) error { return nil }
func (FreeInternalFunding) Settle(int) error     { return nil }
func (FreeInternalFunding) Refund() error        { return nil }

// ---------------------------------------------------------------------------
// WalletFunding - 钱包资金来源实现
// ---------------------------------------------------------------------------

// ErrInsufficientWalletQuota 钱包原子预扣失败（余额不足），未发生任何扣减。
// BillingSession 据此映射为 ErrorCodeInsufficientUserQuota，
// 使 wallet_first 等计费偏好可以回退到订阅。
var ErrInsufficientWalletQuota = errors.New("wallet quota insufficient")

type WalletFunding struct {
	userId                  int
	consumed                int   // 实际预扣的用户额度
	consumedQuota           int   // wallet quota part of the consumed amount
	referralConsumed        int   // referral reward part of the consumed amount (real quota)
	referralDisplayConsumed int64 // referral reward display part of the consumed amount
	holdID                  string
	markUncertain           func()
}

func (w *WalletFunding) Source() string { return BillingSourceWallet }

func (w *WalletFunding) PreConsume(amount int) error {
	if amount <= 0 {
		return nil
	}
	// The referral reward balance is spent before the plain wallet balance:
	// it is promotional money, consuming it does not spend the money the
	// user actually topped up.
	var referralReserved int64
	var referralDisplayReserved int64
	if reserved, display, rErr := model.ReserveReferralQuota(w.userId, int64(amount)); rErr != nil {
		return rErr
	} else {
		referralReserved, referralDisplayReserved = reserved, display
	}
	remaining := amount - int(referralReserved)

	var reserved bool
	var err error
	if remaining <= 0 {
		reserved = true
	} else if w.holdID != "" && !common.BatchUpdateEnabled {
		reserved, err = model.ReserveWalletHoldQuota(w.userId, w.holdID, "relay-precharge", remaining)
	} else {
		reserved, err = model.TryReserveUserQuota(w.userId, remaining)
	}
	if err != nil {
		if w.holdID != "" && !common.BatchUpdateEnabled && w.markUncertain != nil {
			w.markUncertain()
		}
		if referralReserved > 0 {
			_ = model.RefundReferralQuotaWithDisplay(w.userId, referralReserved, referralDisplayReserved)
		}
		return err
	}
	if !reserved {
		if referralReserved > 0 {
			_ = model.RefundReferralQuotaWithDisplay(w.userId, referralReserved, referralDisplayReserved)
		}
		return ErrInsufficientWalletQuota
	}
	w.consumed = amount
	w.referralConsumed = int(referralReserved)
	w.referralDisplayConsumed = referralDisplayReserved
	w.consumedQuota = remaining
	return nil
}

func (w *WalletFunding) Settle(delta int) error {
	if delta == 0 {
		return nil
	}
	if delta > 0 {
		// Additional consumption: the referral balance is spent first as well.
		var extraRef int64
		var extraRefDisplay int64
		if reserved, disp, err := model.ReserveReferralQuota(w.userId, int64(delta)); err == nil {
			extraRef = reserved
			extraRefDisplay = disp
		} else {
			return err
		}
		w.referralConsumed += int(extraRef)
		w.referralDisplayConsumed += extraRefDisplay
		w.consumed += delta
		remaining := delta - int(extraRef)
		w.consumedQuota += remaining
		if remaining <= 0 {
			return nil
		}
		if w.holdID != "" && !common.BatchUpdateEnabled {
			return model.ApplyWalletHoldDelta(w.userId, w.holdID, "relay-final", -remaining)
		}
		return model.DecreaseUserQuota(w.userId, remaining, false)
	}
	// delta < 0: restore what was consumed from the referral balance first,
	// the rest goes back to the wallet balance.
	refundTotal := -delta
	var referralPart int64
	if w.referralConsumed > 0 {
		if int64(w.referralConsumed) < int64(refundTotal) {
			referralPart = int64(w.referralConsumed)
		} else {
			referralPart = int64(refundTotal)
		}
	}
	if referralPart > 0 {
		var dispPart int64
		if int(referralPart) == w.referralConsumed {
			dispPart = w.referralDisplayConsumed
		} else if w.referralConsumed > 0 {
			dispPart = w.referralDisplayConsumed * referralPart / int64(w.referralConsumed)
		}
		if err := model.RefundReferralQuotaWithDisplay(w.userId, referralPart, dispPart); err != nil {
			return err
		}
		w.referralConsumed -= int(referralPart)
		w.referralDisplayConsumed -= dispPart
		if w.referralDisplayConsumed < 0 {
			w.referralDisplayConsumed = 0
		}
	}
	remaining := refundTotal - int(referralPart)
	w.consumed -= refundTotal
	w.consumedQuota -= remaining
	if remaining <= 0 {
		return nil
	}
	if w.holdID != "" && !common.BatchUpdateEnabled {
		return model.ApplyWalletHoldDelta(w.userId, w.holdID, "relay-final", remaining)
	}
	return model.IncreaseUserQuota(w.userId, remaining, false)
}

func (w *WalletFunding) Refund() error {
	if w.consumed <= 0 {
		return nil
	}
	// restore the referral part first, the wallet keeps the rest
	if w.referralConsumed > 0 {
		if err := model.RefundReferralQuotaWithDisplay(w.userId, int64(w.referralConsumed), w.referralDisplayConsumed); err != nil {
			return err
		}
	}
	w.referralConsumed = 0
	w.referralDisplayConsumed = 0
	// the wallet only ever held consumedQuota of the pre-consumed amount
	walletRefund := w.consumedQuota
	w.consumed = 0
	w.consumedQuota = 0
	if walletRefund <= 0 {
		return nil
	}
	// IncreaseUserQuota 是 quota += N 的非幂等操作，不能重试，否则会多退额度。
	// 订阅的 RefundSubscriptionPreConsume 有 requestId 幂等保护所以可以重试。
	if w.holdID != "" && !common.BatchUpdateEnabled {
		return model.ApplyWalletHoldDelta(w.userId, w.holdID, "relay-refund", walletRefund)
	}
	return model.IncreaseUserQuota(w.userId, walletRefund, false)
}

// ---------------------------------------------------------------------------
// SubscriptionFunding - 订阅资金来源实现
// ---------------------------------------------------------------------------

type SubscriptionFunding struct {
	requestId      string
	userId         int
	modelName      string
	amount         int64 // 预扣的订阅额度（subConsume）
	subscriptionId int
	preConsumed    int64
	// 以下字段在 PreConsume 成功后填充，供 RelayInfo 同步使用
	AmountTotal     int64
	AmountUsedAfter int64
	PlanId          int
	PlanTitle       string
}

func (s *SubscriptionFunding) Source() string { return BillingSourceSubscription }

func (s *SubscriptionFunding) PreConsume(_ int) error {
	// amount 参数被忽略，使用内部 s.amount（已在构造时根据 preConsumedQuota 计算）
	res, err := model.PreConsumeUserSubscription(s.requestId, s.userId, s.modelName, 0, s.amount)
	if err != nil {
		return err
	}
	s.subscriptionId = res.UserSubscriptionId
	s.preConsumed = res.PreConsumed
	s.AmountTotal = res.AmountTotal
	s.AmountUsedAfter = res.AmountUsedAfter
	// 获取订阅计划信息
	if planInfo, err := model.GetSubscriptionPlanInfoByUserSubscriptionId(res.UserSubscriptionId); err == nil && planInfo != nil {
		s.PlanId = planInfo.PlanId
		s.PlanTitle = planInfo.PlanTitle
	}
	return nil
}

func (s *SubscriptionFunding) Settle(delta int) error {
	if delta == 0 {
		return nil
	}
	return model.PostConsumeUserSubscriptionDelta(s.subscriptionId, int64(delta))
}

func (s *SubscriptionFunding) Refund() error {
	if s.preConsumed <= 0 {
		return nil
	}
	return refundWithRetry(func() error {
		return model.RefundSubscriptionPreConsume(s.requestId)
	})
}

// refundWithRetry 尝试多次执行退款操作以提高成功率，只能用于基于事务的退款函数！！！！！！
// try to refund with retries, only for refund functions based on transactions!!!
func refundWithRetry(fn func() error) error {
	if fn == nil {
		return nil
	}
	const maxAttempts = 3
	var lastErr error
	for i := 0; i < maxAttempts; i++ {
		if err := fn(); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if i < maxAttempts-1 {
			time.Sleep(time.Duration(200*(i+1)) * time.Millisecond)
		}
	}
	return lastErr
}

// ---------------------------------------------------------------------------
// RequestsFunding - 按请求次数计费资金来源
// ---------------------------------------------------------------------------

var ErrInsufficientRequests = errors.New("requests balance insufficient")

type RequestsFunding struct {
	userId   int
	consumed int
}

func (r *RequestsFunding) Source() string { return BillingSourceRequests }

func (r *RequestsFunding) PreConsume(amount int) error {
	reserved, err := model.TryReserveUserRequests(r.userId, 1)
	if err != nil {
		return err
	}
	if !reserved {
		return ErrInsufficientRequests
	}
	r.consumed = 1
	return nil
}

func (r *RequestsFunding) Settle(delta int) error {
	return nil
}

func (r *RequestsFunding) Refund() error {
	if r.consumed <= 0 {
		return nil
	}
	return model.IncreaseUserRequests(r.userId, r.consumed)
}

// ---------------------------------------------------------------------------
// TokensFunding - 按 Token 余额计费资金来源
// ---------------------------------------------------------------------------

var ErrInsufficientTokens = errors.New("tokens balance insufficient")

type TokensFunding struct {
	userId   int
	consumed int64
}

func (t *TokensFunding) Source() string { return BillingSourceTokens }

func (t *TokensFunding) PreConsume(amount int) error {
	estimated := int64(amount)
	if estimated <= 0 {
		estimated = 100
	}
	reserved, err := model.TryReserveUserTokens(t.userId, estimated)
	if err != nil {
		return err
	}
	if !reserved {
		curr, qErr := model.GetUserTokens(t.userId)
		if qErr == nil && curr > 0 {
			reserved, err = model.TryReserveUserTokens(t.userId, curr)
			if err == nil && reserved {
				t.consumed = curr
				return nil
			}
		}
		return ErrInsufficientTokens
	}
	t.consumed = estimated
	return nil
}

func (t *TokensFunding) Settle(delta int) error {
	if delta == 0 {
		return nil
	}
	if delta > 0 {
		// Never let a post-consumption settlement push the prepaid token pool
		// into debt; consume at most the remaining balance and stop requests
		// on the next PreConsume.
		curr, err := model.GetUserTokens(t.userId)
		if err != nil {
			return err
		}
		if curr <= 0 {
			return ErrInsufficientTokens
		}
		actual := min(int64(delta), curr)
		if err := model.DecreaseUserTokens(t.userId, actual); err != nil {
			return err
		}
		t.consumed += actual
		return nil
	}
	refund := int64(-delta)
	if err := model.IncreaseUserTokens(t.userId, refund); err != nil {
		return err
	}
	t.consumed -= refund
	if t.consumed < 0 {
		t.consumed = 0
	}
	return nil
}

func (t *TokensFunding) Refund() error {
	if t.consumed <= 0 {
		return nil
	}
	amount := t.consumed
	t.consumed = 0
	return model.IncreaseUserTokens(t.userId, amount)
}
