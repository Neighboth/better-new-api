package service

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// BillingSession - 统一计费会话
// ---------------------------------------------------------------------------

// BillingSession 封装单次请求的预扣费/结算/退款生命周期。
// 实现 relaycommon.BillingSettler 接口。
type BillingSession struct {
	relayInfo             *relaycommon.RelayInfo
	billingModelName      string
	balanceModelAliases   []string
	funding               FundingSource
	preConsumedQuota      int // 实际预扣额度（信任用户可能为 0）
	modelBalanceAvailable int64
	hasModelBalanceLimit  bool
	tokenConsumed         int  // 令牌额度实际扣减量
	extraReserved         int  // 发送前补充预扣的额度（订阅退款时需要单独回滚）
	trusted               bool // 是否命中信任额度旁路
	fundingSettled        bool // funding.Settle 已成功，资金来源已提交
	settled               bool // Settle 全部完成（资金 + 令牌）
	refunded              bool // Refund 已调用
	reserveSequence       uint64
	reserveEvent          string
	reserveUncertain      bool
	mu                    sync.Mutex
}

// Settle 根据实际消耗额度进行结算。
// 资金来源和令牌额度分两步提交：若资金来源已提交但令牌调整失败，
// 会标记 fundingSettled 防止 Refund 对已提交的资金来源执行退款。
func (s *BillingSession) Settle(actualQuota int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settled {
		return nil
	}
	if s.reserveUncertain {
		return errors.New("wallet reservation requires reconciliation")
	}
	delta := actualQuota - s.preConsumedQuota
	if s.hasModelBalanceLimit && (s.funding.Source() == BillingSourceWallet || s.funding.Source() == BillingSourceTokens) && int64(actualQuota) > s.modelBalanceAvailable {
		return fmt.Errorf("model %s is restricted to the available redemption balance", s.billingModelName)
	}
	// 1) 调整资金来源（仅在尚未提交时执行，防止重复调用）
	if delta != 0 && !s.fundingSettled {
		if err := s.funding.Settle(delta); err != nil {
			return err
		}
		s.fundingSettled = true
	}
	// 2) 调整令牌额度
	var tokenErr error
	if delta != 0 && !s.relayInfo.IsPlayground {
		if delta > 0 {
			tokenErr = model.DecreaseTokenQuota(s.relayInfo.TokenId, s.relayInfo.TokenKey, delta)
		} else {
			tokenErr = model.IncreaseTokenQuota(s.relayInfo.TokenId, s.relayInfo.TokenKey, -delta)
		}
		if tokenErr != nil {
			// 资金来源已提交，令牌调整失败只能记录日志；标记 settled 防止 Refund 误退资金
			common.SysLog(fmt.Sprintf("error adjusting token quota after funding settled (userId=%d, tokenId=%d, delta=%d): %s",
				s.relayInfo.UserId, s.relayInfo.TokenId, delta, tokenErr.Error()))
		}
	}
	// 3) 更新 relayInfo 上的订阅 PostDelta（用于日志）
	if s.funding.Source() == BillingSourceSubscription {
		s.relayInfo.SubscriptionPostDelta += int64(delta)
	}
	// 4) 扣减受限兑换包额度（Requirement 24）
	if s.funding.Source() == BillingSourceWallet && actualQuota > 0 {
		_, _ = model.DeductUserBalancePackage(s.relayInfo.UserId, s.billingModelName, 0, int64(actualQuota), s.balanceModelAliases...)
	} else if s.funding.Source() == BillingSourceTokens && actualQuota > 0 {
		_, _ = model.DeductUserBalancePackage(s.relayInfo.UserId, s.billingModelName, 2, int64(actualQuota), s.balanceModelAliases...)
	} else if s.funding.Source() == BillingSourceRequests {
		_, _ = model.DeductUserBalancePackage(s.relayInfo.UserId, s.billingModelName, 1, 1, s.balanceModelAliases...)
	}
	s.settled = true
	return tokenErr
}

// Refund 退还所有预扣费，幂等安全，异步执行。
func (s *BillingSession) Refund(c *gin.Context) {
	s.mu.Lock()
	if s.settled || s.refunded || !s.needsRefundLocked() {
		s.mu.Unlock()
		return
	}
	s.refunded = true
	s.mu.Unlock()

	logger.LogInfo(c, fmt.Sprintf("用户 %d 请求失败, 返还预扣费（token_quota=%s, funding=%s）",
		s.relayInfo.UserId,
		logger.FormatQuota(s.tokenConsumed),
		s.funding.Source(),
	))

	// 复制需要的值到闭包中
	tokenId := s.relayInfo.TokenId
	tokenKey := s.relayInfo.TokenKey
	isPlayground := s.relayInfo.IsPlayground
	tokenConsumed := s.tokenConsumed
	extraReserved := s.extraReserved
	subscriptionId := s.relayInfo.SubscriptionId
	funding := s.funding

	func() {
		// 1) 退还资金来源
		if err := funding.Refund(); err != nil {
			c.Set(common.WalletTransferHoldRetainContextKey, true)
			common.SysLog("error refunding billing source: " + err.Error())
		}
		if extraReserved > 0 && funding.Source() == BillingSourceSubscription && subscriptionId > 0 {
			if err := model.PostConsumeUserSubscriptionDelta(subscriptionId, -int64(extraReserved)); err != nil {
				c.Set(common.WalletTransferHoldRetainContextKey, true)
				common.SysLog("error refunding subscription extra reserved quota: " + err.Error())
			}
		}
		// 2) 退还令牌额度
		if tokenConsumed > 0 && !isPlayground {
			if err := model.IncreaseTokenQuota(tokenId, tokenKey, tokenConsumed); err != nil {
				c.Set(common.WalletTransferHoldRetainContextKey, true)
				common.SysLog("error refunding token quota: " + err.Error())
			}
		}
	}()
}

// NeedsRefund 返回是否存在需要退还的预扣状态。
func (s *BillingSession) NeedsRefund() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.needsRefundLocked()
}

func (s *BillingSession) needsRefundLocked() bool {
	if s.settled || s.refunded || s.fundingSettled {
		// fundingSettled 时资金来源已提交结算，不能再退预扣费
		return false
	}
	if s.tokenConsumed > 0 {
		return true
	}
	// 订阅可能在 tokenConsumed=0 时仍预扣了额度
	if sub, ok := s.funding.(*SubscriptionFunding); ok && sub.preConsumed > 0 {
		return true
	}
	return false
}

// GetPreConsumedQuota 返回实际预扣的额度。
func (s *BillingSession) GetPreConsumedQuota() int {
	return s.preConsumedQuota
}

// ReferralConsumedQuota returns the portion of quota funded by promotional
// referral credits so users.used_quota reflects only real wallet spend.
func (s *BillingSession) ReferralConsumedQuota() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if wallet, ok := s.funding.(*WalletFunding); ok && wallet.referralConsumed > 0 {
		return wallet.referralConsumed
	}
	return 0
}

// ReferralConsumedDisplay returns the display-equivalent referral balance
// deducted during this billing session so async task refunds restore the exact
// display amount.
func (s *BillingSession) ReferralConsumedDisplay() int64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if wallet, ok := s.funding.(*WalletFunding); ok && wallet.referralDisplayConsumed > 0 {
		return wallet.referralDisplayConsumed
	}
	return 0
}

func (s *BillingSession) Reserve(targetQuota int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.reserveUncertain {
		return errors.New("wallet reservation requires reconciliation")
	}
	if s.settled || s.refunded || s.trusted || targetQuota <= s.preConsumedQuota {
		return nil
	}
	if s.hasModelBalanceLimit && int64(targetQuota) > s.modelBalanceAvailable {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("model %s is restricted to the available redemption balance", s.billingModelName),
			types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
			types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
	}

	delta := targetQuota - s.preConsumedQuota
	if delta <= 0 {
		return nil
	}

	if err := s.reserveFunding(delta); err != nil {
		return err
	}
	if err := s.reserveToken(delta); err != nil {
		if !errors.Is(err, ErrInsufficientTokenQuota) {
			s.reserveUncertain = true
			if funding, ok := s.funding.(*WalletFunding); ok && funding.markUncertain != nil {
				funding.markUncertain()
			}
		}
		s.rollbackFundingReserve(delta)
		return err
	}

	s.preConsumedQuota += delta
	s.tokenConsumed += delta
	s.extraReserved += delta
	s.syncRelayInfo()
	return nil
}

// ---------------------------------------------------------------------------
// PreConsume - 统一预扣费入口（含信任额度旁路）
// ---------------------------------------------------------------------------

// preConsume 执行预扣费：信任检查 -> 令牌预扣 -> 资金来源预扣。
// 任一步骤失败时原子回滚已完成的步骤。
func (s *BillingSession) preConsume(c *gin.Context, quota int) *types.NewAPIError {
	effectiveQuota := quota

	// ---- 信任额度旁路 ----
	if s.shouldTrust(c) {
		s.trusted = true
		effectiveQuota = 0
		logger.LogInfo(c, fmt.Sprintf("用户 %d 额度充足, 信任且不需要预扣费 (funding=%s)", s.relayInfo.UserId, s.funding.Source()))
	} else if effectiveQuota > 0 {
		logger.LogInfo(c, fmt.Sprintf("用户 %d 需要预扣费 %s (funding=%s)", s.relayInfo.UserId, logger.FormatQuota(effectiveQuota), s.funding.Source()))
	}

	// ---- 1) 预扣令牌额度 ----
	if effectiveQuota > 0 {
		if err := PreConsumeTokenQuota(s.relayInfo, effectiveQuota); err != nil {
			if !errors.Is(err, ErrInsufficientTokenQuota) {
				c.Set(common.WalletTransferHoldRetainContextKey, true)
			}
			return types.NewErrorWithStatusCode(err, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		s.tokenConsumed = effectiveQuota
	}

	// ---- 2) 预扣资金来源 ----
	if err := s.funding.PreConsume(effectiveQuota); err != nil {
		// 预扣费失败，回滚令牌额度
		if s.tokenConsumed > 0 && !s.relayInfo.IsPlayground {
			if rollbackErr := model.IncreaseTokenQuota(s.relayInfo.TokenId, s.relayInfo.TokenKey, s.tokenConsumed); rollbackErr != nil {
				c.Set(common.WalletTransferHoldRetainContextKey, true)
				common.SysLog(fmt.Sprintf("error rolling back token quota (userId=%d, tokenId=%d, amount=%d, fundingErr=%s): %s",
					s.relayInfo.UserId, s.relayInfo.TokenId, s.tokenConsumed, err.Error(), rollbackErr.Error()))
			}
			s.tokenConsumed = 0
		}
		// TODO: model 层应定义哨兵错误（如 ErrNoActiveSubscription），用 errors.Is 替代字符串匹配
		if errors.Is(err, ErrInsufficientWalletQuota) {
			userQuota, quotaErr := model.GetUserQuota(s.relayInfo.UserId, false)
			if quotaErr != nil {
				userQuota = 0
			}
			return types.NewErrorWithStatusCode(
				fmt.Errorf("用户额度不足, 剩余额度: %s", logger.FormatQuota(userQuota)),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		if errors.Is(err, ErrInsufficientRequests) {
			return types.NewErrorWithStatusCode(
				fmt.Errorf("用户请求次数不足"),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		if errors.Is(err, ErrInsufficientTokens) {
			return types.NewErrorWithStatusCode(
				fmt.Errorf("用户 Token 余额不足"),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		errMsg := err.Error()
		if strings.Contains(errMsg, "no active subscription") || strings.Contains(errMsg, "subscription quota insufficient") {
			return types.NewErrorWithStatusCode(fmt.Errorf("订阅额度不足或未配置订阅: %s", errMsg), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}

	s.preConsumedQuota = effectiveQuota

	// ---- 同步 RelayInfo 兼容字段 ----
	s.syncRelayInfo()

	return nil
}

func (s *BillingSession) reserveFunding(delta int) error {
	switch funding := s.funding.(type) {
	case *WalletFunding:
		// 与结算补扣（SettleBilling 正差额 → WalletFunding.Settle）语义一致：
		// 全额无条件扣减，余额不足的部分记为欠费（余额可为负），不中断请求，
		// 保证日志记录的预扣额度与用户余额的实际变动始终对账一致。
		// DecreaseUserQuota 仅在数据库错误时失败。
		var err error
		if funding.holdID != "" && !common.BatchUpdateEnabled {
			s.reserveSequence++
			s.reserveEvent = fmt.Sprintf("relay-reserve-%d", s.reserveSequence)
			err = model.ApplyWalletHoldDelta(funding.userId, funding.holdID, s.reserveEvent, -delta)
		} else {
			err = model.DecreaseUserQuota(funding.userId, delta, false)
		}
		if err != nil {
			s.reserveUncertain = true
			if funding.markUncertain != nil {
				funding.markUncertain()
			}
			return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
		}
		funding.consumed += delta
		funding.consumedQuota += delta
		return nil
	case *SubscriptionFunding:
		if err := model.PostConsumeUserSubscriptionDelta(funding.subscriptionId, int64(delta)); err != nil {
			return types.NewErrorWithStatusCode(
				fmt.Errorf("订阅额度不足或未配置订阅: %s", err.Error()),
				types.ErrorCodeInsufficientUserQuota,
				http.StatusForbidden,
				types.ErrOptionWithSkipRetry(),
				types.ErrOptionWithNoRecordErrorLog(),
			)
		}
		return nil
	case *RequestsFunding:
		return nil
	case *TokensFunding:
		if err := model.DecreaseUserTokens(funding.userId, int64(delta)); err != nil {
			return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
		}
		funding.consumed += int64(delta)
		return nil
	default:
		return types.NewError(fmt.Errorf("unsupported funding source: %s", s.funding.Source()), types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
}

func (s *BillingSession) rollbackFundingReserve(delta int) {
	switch funding := s.funding.(type) {
	case *WalletFunding:
		// The referral reward balance is spent before the plain wallet, so a
		// rollback gives it back first - the wallet only receives its own share.
		referralPart := funding.referralConsumed
		if referralPart > delta {
			referralPart = delta
		}
		if referralPart > 0 {
			var dispPart int64
			if referralPart == funding.referralConsumed {
				dispPart = funding.referralDisplayConsumed
			} else if funding.referralConsumed > 0 {
				dispPart = funding.referralDisplayConsumed * int64(referralPart) / int64(funding.referralConsumed)
			}
			if err := model.RefundReferralQuotaWithDisplay(funding.userId, int64(referralPart), dispPart); err != nil {
				common.SysLog("error rolling back referral portion of wallet funding reserve: " + err.Error())
			} else {
				funding.referralConsumed -= referralPart
				funding.referralDisplayConsumed -= dispPart
				if funding.referralDisplayConsumed < 0 {
					funding.referralDisplayConsumed = 0
				}
			}
		}
		walletPart := delta - referralPart
		if walletPart <= 0 {
			funding.consumed -= delta
			return
		}

		var err error
		if funding.holdID != "" && !common.BatchUpdateEnabled {
			err = model.ApplyWalletHoldDelta(funding.userId, funding.holdID, s.reserveEvent+"-rollback", walletPart)
		} else {
			err = model.IncreaseUserQuota(funding.userId, walletPart, false)
		}
		if err != nil {
			s.reserveUncertain = true
			if funding.markUncertain != nil {
				funding.markUncertain()
			}
			common.SysLog("error rolling back wallet funding reserve: " + err.Error())
		} else {
			funding.consumed -= delta
			funding.consumedQuota -= walletPart
		}
	case *SubscriptionFunding:
		if err := model.PostConsumeUserSubscriptionDelta(funding.subscriptionId, -int64(delta)); err != nil {
			common.SysLog("error rolling back subscription funding reserve: " + err.Error())
		}
	case *RequestsFunding:
		return
	case *TokensFunding:
		if err := model.IncreaseUserTokens(funding.userId, int64(delta)); err != nil {
			common.SysLog("error rolling back tokens funding reserve: " + err.Error())
		} else {
			funding.consumed -= int64(delta)
		}
	}
}

func (s *BillingSession) reserveToken(delta int) error {
	if delta <= 0 || s.relayInfo.IsPlayground {
		return nil
	}
	if err := PreConsumeTokenQuota(s.relayInfo, delta); err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodePreConsumeTokenQuotaFailed, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
	}
	return nil
}

// shouldTrust 统一信任额度检查，适用于钱包和订阅。
func (s *BillingSession) shouldTrust(c *gin.Context) bool {
	// A wallet hold protects against transfers only after it exists; a cached
	// pre-transfer balance must never authorize the zero-precharge bypass.
	// Use the ordinary SQL-backed precharge for held wallet operations.
	if wallet, ok := s.funding.(*WalletFunding); ok && wallet.holdID != "" && !common.BatchUpdateEnabled {
		return false
	}
	// 异步任务（ForcePreConsume=true）必须预扣全额，不允许信任旁路
	if s.relayInfo.ForcePreConsume {
		return false
	}

	trustQuota := common.GetTrustQuota()
	if trustQuota <= 0 {
		return false
	}

	// 检查令牌是否充足
	tokenTrusted := s.relayInfo.TokenUnlimited
	if !tokenTrusted {
		tokenQuota := c.GetInt("token_quota")
		tokenTrusted = tokenQuota > trustQuota
	}
	if !tokenTrusted {
		return false
	}

	switch s.funding.Source() {
	case BillingSourceWallet:
		return s.relayInfo.UserQuota > trustQuota
	case BillingSourceRequests:
		reqs, _ := model.GetUserRequests(s.relayInfo.UserId)
		return reqs > 10
	case BillingSourceTokens:
		toks, _ := model.GetUserTokens(s.relayInfo.UserId)
		return toks > int64(trustQuota)
	case BillingSourceSubscription:
		// 订阅不能启用信任旁路。原因：
		// 1. PreConsumeUserSubscription 要求 amount>0 来创建预扣记录并锁定订阅
		// 2. SubscriptionFunding.PreConsume 忽略参数，始终用 s.amount 预扣
		// 3. 若信任旁路将 effectiveQuota 设为 0，会导致 preConsumedQuota 与实际订阅预扣不一致
		return false
	default:
		return false
	}
}

// syncRelayInfo 将 BillingSession 的状态同步到 RelayInfo 的兼容字段上。
func (s *BillingSession) syncRelayInfo() {
	info := s.relayInfo
	info.FinalPreConsumedQuota = s.preConsumedQuota
	info.BillingSource = s.funding.Source()

	if sub, ok := s.funding.(*SubscriptionFunding); ok {
		info.SubscriptionId = sub.subscriptionId
		info.SubscriptionPreConsumed = sub.preConsumed + int64(s.extraReserved)
		info.SubscriptionPostDelta = 0
		info.SubscriptionAmountTotal = sub.AmountTotal
		info.SubscriptionAmountUsedAfterPreConsume = sub.AmountUsedAfter + int64(s.extraReserved)
		info.SubscriptionPlanId = sub.PlanId
		info.SubscriptionPlanTitle = sub.PlanTitle
	} else {
		info.SubscriptionId = 0
		info.SubscriptionPreConsumed = 0
	}
}

// ---------------------------------------------------------------------------
// NewBillingSession 工厂 - 根据计费偏好创建会话并处理回退
// ---------------------------------------------------------------------------

// NewBillingSession 根据用户计费优先级配置创建 BillingSession，支持 4'lü Harcama Havuzu (İstek, Abonelik, Token, Bakiye).
func NewBillingSession(c *gin.Context, relayInfo *relaycommon.RelayInfo, preConsumedQuota int) (*BillingSession, *types.NewAPIError) {
	if relayInfo == nil {
		return nil, types.NewError(fmt.Errorf("relayInfo is nil"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	billingModel := relayInfo.GetBillingModelName()
	aliases := relayInfo.BillingModelAliases
	if aliases == nil {
		aliases = []string{relayInfo.GetUpstreamModelName(), relayInfo.RequestedModelName}
	}
	aliases = append([]string(nil), aliases...)
	if c != nil && c.GetBool("internal_free_relay") {
		relayInfo.IsPlayground = true
		return &BillingSession{
			relayInfo:           relayInfo,
			billingModelName:    billingModel,
			balanceModelAliases: aliases,
			funding:             FreeInternalFunding{},
			trusted:             true,
			fundingSettled:      true,
			settled:             true,
		}, nil
	}

	tryRequests := func() (*BillingSession, *types.NewAPIError) {
		if !model.IsBillingRequestsEnabled() || !model.IsModelAllowedInPool("requests", billingModel) {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("requests billing disabled or model %s not allowed", billingModel), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		reqBalance, err := model.GetUserRequests(relayInfo.UserId)
		if err != nil || reqBalance <= 0 {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("insufficient requests"), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		available, restricted, err := model.UserBalancePackageAvailable(relayInfo.UserId, billingModel, 1, int64(reqBalance), aliases...)
		if err != nil || available < 1 {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("model %s is not allowed by the available request balance", billingModel), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		session := &BillingSession{
			relayInfo:             relayInfo,
			funding:               &RequestsFunding{userId: relayInfo.UserId},
			billingModelName:      billingModel,
			balanceModelAliases:   aliases,
			modelBalanceAvailable: available,
			hasModelBalanceLimit:  restricted,
		}
		if apiErr := session.preConsume(c, 1); apiErr != nil {
			return nil, apiErr
		}
		return session, nil
	}

	tryTokens := func() (*BillingSession, *types.NewAPIError) {
		if !model.IsBillingTokensEnabled() || !model.IsModelAllowedInPool("tokens", billingModel) {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("tokens billing disabled or model %s not allowed", billingModel), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		tokensBalance, err := model.GetUserTokens(relayInfo.UserId)
		if err != nil || tokensBalance <= 0 {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("insufficient tokens"), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		available, restricted, err := model.UserBalancePackageAvailable(relayInfo.UserId, billingModel, 2, tokensBalance, aliases...)
		if err != nil || available <= 0 {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("model %s is not allowed by the available token balance", billingModel), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		session := &BillingSession{
			relayInfo:             relayInfo,
			funding:               &TokensFunding{userId: relayInfo.UserId},
			billingModelName:      billingModel,
			balanceModelAliases:   aliases,
			modelBalanceAvailable: available,
			hasModelBalanceLimit:  restricted,
		}
		if apiErr := session.preConsume(c, preConsumedQuota); apiErr != nil {
			return nil, apiErr
		}
		return session, nil
	}

	trySubscription := func() (*BillingSession, *types.NewAPIError) {
		if !model.IsBillingSubscriptionEnabled() || !model.IsModelAllowedInPool("subscription", billingModel) {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("subscription billing disabled or model %s not allowed", billingModel), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		hasSub, subCheckErr := model.HasActiveUserSubscription(relayInfo.UserId)
		if subCheckErr != nil || !hasSub {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("no active subscription"), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		subConsume := int64(preConsumedQuota)
		if subConsume <= 0 {
			subConsume = 1
		}
		session := &BillingSession{
			relayInfo:           relayInfo,
			billingModelName:    billingModel,
			balanceModelAliases: aliases,
			funding: &SubscriptionFunding{
				requestId: relayInfo.RequestId,
				userId:    relayInfo.UserId,
				modelName: billingModel,
				amount:    subConsume,
			},
		}
		if apiErr := session.preConsume(c, int(subConsume)); apiErr != nil {
			return nil, apiErr
		}
		return session, nil
	}

	tryWallet := func() (*BillingSession, *types.NewAPIError) {
		if !model.IsBillingWalletEnabled() || !model.IsModelAllowedInPool("wallet", billingModel) {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("wallet billing disabled or model %s not allowed", billingModel), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden)
		}
		// A stale cache may reflect funds already converted into codes. Once a
		// durable request hold exists the SQL user row is the spending authority.
		fromDB := c.GetString(common.WalletTransferHoldContextKey) != "" && !common.BatchUpdateEnabled
		userQuota, err := model.GetUserQuota(relayInfo.UserId, fromDB)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		}
		refQuota, refErr := model.GetReferralQuota(relayInfo.UserId)
		if refErr != nil {
			return nil, types.NewError(refErr, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		}
		effectiveWalletQuota := int64(userQuota) + refQuota
		if preConsumedQuota > 0 && effectiveWalletQuota <= 0 {
			return nil, types.NewErrorWithStatusCode(
				fmt.Errorf("用户额度不足, 剩余额度: %s", logger.FormatQuota(int(effectiveWalletQuota))),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		if preConsumedQuota > 0 && effectiveWalletQuota-int64(preConsumedQuota) < 0 {
			return nil, types.NewErrorWithStatusCode(
				fmt.Errorf("预扣费额度失败, 用户剩余额度: %s, 需要预扣费额度: %s", logger.FormatQuota(int(effectiveWalletQuota)), logger.FormatQuota(preConsumedQuota)),
				types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
				types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		available, restricted, err := model.UserBalancePackageAvailable(relayInfo.UserId, billingModel, 0, effectiveWalletQuota, aliases...)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		}
		if int64(preConsumedQuota) > available {
			return nil, types.NewErrorWithStatusCode(fmt.Errorf("model %s is not allowed by the available balance", billingModel), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
		}
		relayInfo.UserQuota = userQuota

		session := &BillingSession{
			relayInfo:             relayInfo,
			funding:               &WalletFunding{userId: relayInfo.UserId, holdID: c.GetString(common.WalletTransferHoldContextKey), markUncertain: func() { c.Set(common.WalletTransferHoldRetainContextKey, true) }},
			billingModelName:      billingModel,
			balanceModelAliases:   aliases,
			modelBalanceAvailable: available,
			hasModelBalanceLimit:  restricted,
		}
		if apiErr := session.preConsume(c, preConsumedQuota); apiErr != nil {
			return nil, apiErr
		}
		return session, nil
	}

	// Resolve priority list
	var priority []string
	if len(relayInfo.UserSetting.BillingPriority) > 0 {
		priority = relayInfo.UserSetting.BillingPriority
	} else {
		pref := common.NormalizeBillingPreference(relayInfo.UserSetting.BillingPreference)
		switch pref {
		case "subscription_only":
			priority = []string{BillingSourceSubscription}
		case "wallet_only":
			priority = []string{BillingSourceWallet}
		case "wallet_first":
			priority = []string{BillingSourceWallet, BillingSourceSubscription}
		case "subscription_first":
			fallthrough
		default:
			priority = []string{BillingSourceRequests, BillingSourceSubscription, BillingSourceTokens, BillingSourceWallet}
		}
	}

	// Filter by site-wide enabled billing types and the model filters of each
	// pool. The user's list is a spending preference, not a hard gate: every
	// other enabled pool is still tried afterwards so a funded balance (for
	// example the USD wallet) can pay for any model regardless of how that
	// model is priced or which pool the preference happens to list first.
	poolEnabled := map[string]bool{
		BillingSourceRequests:     model.IsBillingRequestsEnabled() && model.IsModelAllowedInPool("requests", billingModel),
		BillingSourceTokens:       model.IsBillingTokensEnabled() && model.IsModelAllowedInPool("tokens", billingModel),
		BillingSourceSubscription: model.IsBillingSubscriptionEnabled() && model.IsModelAllowedInPool("subscription", billingModel),
		BillingSourceWallet:       model.IsBillingWalletEnabled() && model.IsModelAllowedInPool("wallet", billingModel),
	}
	activePriority := make([]string, 0, len(priority)+4)
	attempted := make(map[string]bool, 4)
	for _, src := range priority {
		if poolEnabled[src] && !attempted[src] {
			attempted[src] = true
			activePriority = append(activePriority, src)
		}
	}
	for _, src := range []string{BillingSourceRequests, BillingSourceSubscription, BillingSourceTokens, BillingSourceWallet} {
		if poolEnabled[src] && !attempted[src] {
			attempted[src] = true
			activePriority = append(activePriority, src)
		}
	}

	// Cascade through every usable pool in preference order.
	for _, source := range activePriority {
		var session *BillingSession
		var apiErr *types.NewAPIError

		switch source {
		case BillingSourceRequests:
			session, apiErr = tryRequests()
		case BillingSourceTokens:
			session, apiErr = tryTokens()
		case BillingSourceSubscription:
			session, apiErr = trySubscription()
		case BillingSourceWallet:
			session, apiErr = tryWallet()
		}

		if apiErr == nil && session != nil {
			return session, nil
		}
	}

	if preConsumedQuota <= 0 {
		return &BillingSession{
			relayInfo:           relayInfo,
			billingModelName:    billingModel,
			balanceModelAliases: aliases,
			funding:             &WalletFunding{userId: relayInfo.UserId},
		}, nil
	}

	return nil, types.NewErrorWithStatusCode(
		fmt.Errorf("bütçe havuzlarınız tükendi (öncelik sırası: %v)", activePriority),
		types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
		types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog(),
	)
}
