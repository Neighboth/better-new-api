/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package controller

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type CryptoWalletItem struct {
	Id           string  `json:"id"`
	Network      string  `json:"network"`
	Address      string  `json:"address"`
	QrCode       string  `json:"qr_code,omitempty"`
	MinDeposit   float64 `json:"min_deposit,omitempty"`
	Instructions string  `json:"instructions,omitempty"`
}

func isCryptoTopUpEnabled() bool {
	if !isPaymentComplianceConfirmed() {
		return false
	}
	return hasPayMethodSlug(operation_setting.PayMethods, model.PaymentMethodCrypto)
}

func getCryptoMinTopup() int {
	common.OptionMapRWMutex.RLock()
	val := common.OptionMap["CryptoMinTopup"]
	common.OptionMapRWMutex.RUnlock()
	if val != "" {
		if n, err := strconv.Atoi(val); err == nil && n > 0 {
			return n
		}
	}
	return operation_setting.MinTopUp
}

func GetCryptoWallets() []CryptoWalletItem {
	var wallets []CryptoWalletItem
	common.OptionMapRWMutex.RLock()
	jsonStr := common.OptionMap["CryptoWallets"]
	common.OptionMapRWMutex.RUnlock()
	if jsonStr != "" && jsonStr != "[]" {
		_ = common.UnmarshalJsonStr(jsonStr, &wallets)
	}
	return wallets
}

type CreateCryptoDepositRequest struct {
	Purpose   string  `json:"purpose"`
	ModelID   int     `json:"model_id"`
	AmountUSD string  `json:"amount_usd"`
	RequestID string  `json:"request_id"`
	Amount    float64 `json:"amount"`
	WalletId  string  `json:"wallet_id"`
	Network   string  `json:"network"`
}

func CreateCryptoDeposit(c *gin.Context) {
	if !isCryptoTopUpEnabled() {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Kripto ile yükleme şu anda etkin değil",
		})
		return
	}

	var req CreateCryptoDepositRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Geçersiz istek parametreleri",
		})
		return
	}

	if req.Purpose == model.PaymentPurposeDonation {
		createManualCryptoDonation(c, req)
		return
	}
	if (req.Purpose != "" && req.Purpose != model.PaymentPurposeWallet) || req.ModelID != 0 || req.AmountUSD != "" {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	minTopup := float64(getCryptoMinTopup())
	if math.IsNaN(req.Amount) || math.IsInf(req.Amount, 0) || req.Amount <= 0 || req.Amount > 1000000 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid deposit amount",
		})
		return
	}
	if req.Amount < minTopup {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("Minimum deposit amount is $%.2f", minTopup),
		})
		return
	}

	userId := c.GetInt("id")
	username := c.GetString("username")
	if username == "" {
		u, _ := model.GetUserById(userId, false)
		if u != nil {
			username = u.Username
		}
	}

	wallets := GetCryptoWallets()
	var selectedWallet *CryptoWalletItem
	for _, w := range wallets {
		if w.Id == req.WalletId || strings.EqualFold(w.Network, req.Network) {
			selectedWallet = &w
			break
		}
	}

	if selectedWallet == nil && len(wallets) > 0 {
		selectedWallet = &wallets[0]
	}

	if selectedWallet == nil || strings.TrimSpace(selectedWallet.Address) == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Geçerli bir kripto cüzdanı bulunamadı, lütfen sistem yöneticisine başvurun",
		})
		return
	}

	if selectedWallet.MinDeposit > 0 && req.Amount < selectedWallet.MinDeposit {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("Bu ağ (%s) için minimum yükleme tutarı $%.2f olmalıdır", selectedWallet.Network, selectedWallet.MinDeposit),
		})
		return
	}

	group, _ := model.GetUserGroup(userId, true)
	_ = group

	// Calculate quota from USD amount
	quotaToAdd, quotaErr := common.QuotaFromDecimalStrict(
		decimal.NewFromFloat(req.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
	)
	if quotaErr != nil || quotaToAdd <= 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Hesaplanan bakiye geçersiz",
		})
		return
	}

	deposit := &model.CryptoDeposit{
		UserId:   userId,
		Username: username,
		Network:  selectedWallet.Network,
		Address:  selectedWallet.Address,
		Amount:   req.Amount,
		Quota:    int64(quotaToAdd),
	}

	if err := model.CreateCryptoDeposit(deposit); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Ödeme kaydı oluşturulamadı: " + err.Error(),
		})
		return
	}

	common.OptionMapRWMutex.RLock()
	instructions := common.OptionMap["CryptoInstructions"]
	common.OptionMapRWMutex.RUnlock()

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Ödeme referansı başarıyla oluşturuldu",
		"data": gin.H{
			"id":             deposit.Id,
			"reference_code": deposit.ReferenceCode,
			"trade_no":       deposit.TradeNo,
			"network":        deposit.Network,
			"address":        deposit.Address,
			"amount":         deposit.Amount,
			"quota":          deposit.Quota,
			"qr_code":        selectedWallet.QrCode,
			"instructions":   instructions,
		},
	})
}

// Manual donations share the reviewed transfer UI, never the credit calculation.
func createManualCryptoDonation(c *gin.Context, req CreateCryptoDepositRequest) {
	c.Header("Cache-Control", "private, no-store")
	userID := c.GetInt("id")
	input := service.PaymentOrderRequest{Purpose: req.Purpose, ModelID: req.ModelID, AmountUSD: req.AmountUSD, RequestID: req.RequestID, Provider: model.DonationProviderCrypto, GuestKey: c.GetString("donation_guest_key")}
	amount, _, key, err := validateLegacyDonationRequest(userID, input)
	if err != nil || req.WalletId == "" || req.Network == "" || (req.Amount != 0 && req.Amount != amount.InexactFloat64()) {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	for _, wallet := range GetCryptoWallets() {
		if wallet.Id != req.WalletId || wallet.Network != req.Network || strings.TrimSpace(wallet.Address) == "" || strings.TrimSpace(wallet.Network) == "" || strings.TrimSpace(wallet.Id) == "" || wallet.MinDeposit < 0 {
			continue
		}
		if amount.LessThan(decimal.NewFromFloat(wallet.MinDeposit)) {
			break
		}
		user := &model.User{Username: "Guest"}
		if userID > 0 {
			user, err = model.GetUserById(userID, false)
			if err != nil || user == nil {
				break
			}
		}

		deposit := &model.CryptoDeposit{UserId: userID, GuestKey: input.GuestKey, Username: user.Username, ModelID: req.ModelID, Network: wallet.Network, Address: wallet.Address, AmountUSD: amount.StringFixed(2), Amount: amount.InexactFloat64()}
		err = model.CreateCryptoDonationForRequest(deposit, key)
		if err != nil {
			paymentAPIError(c, http.StatusConflict)
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": deposit})
		return
	}
	paymentAPIError(c, http.StatusBadRequest)
}

type SubmitCryptoTxHashRequest struct {
	Id            int    `json:"id"`
	TxHash        string `json:"tx_hash"`
	SenderAddress string `json:"sender_address"`
}

func SubmitCryptoTxHash(c *gin.Context) {
	var req SubmitCryptoTxHashRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Geçersiz istek parametreleri",
		})
		return
	}

	if req.Id <= 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Ödeme ID belirtilmelidir",
		})
		return
	}

	userId := c.GetInt("id")
	deposit, err := model.SubmitCryptoTxHash(userId, req.Id, req.TxHash, req.SenderAddress, c.GetString("donation_guest_key"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	message := "İşlem özeti (TxID) başarıyla kaydedildi. Ödemeniz incelendikten sonra bakiyeniz tanımlanacaktır."
	if deposit.Purpose == model.PaymentPurposeDonation {
		message = "Donation notice pending review"
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": message,
		"data":    deposit,
	})
}

func GetUserCryptoDeposits(c *gin.Context) {
	userId := c.GetInt("id")
	p, _ := strconv.Atoi(c.DefaultQuery("p", "0"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "10"))
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 10
	}
	offset := p * pageSize

	purpose := c.DefaultQuery("purpose", model.PaymentPurposeWallet)
	if purpose != model.PaymentPurposeWallet && purpose != model.PaymentPurposeDonation {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	deposits, total, err := model.GetUserCryptoDeposits(userId, offset, pageSize, purpose)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Kayıtlar getirilemedi: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items": deposits,
			"total": total,
		},
	})
}

func GetAdminCryptoDeposits(c *gin.Context) {
	p, _ := strconv.Atoi(c.DefaultQuery("p", "0"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	offset := p * pageSize
	status := c.DefaultQuery("status", "")
	keyword := c.DefaultQuery("keyword", "")

	deposits, total, err := model.GetAdminCryptoDeposits(status, keyword, offset, pageSize)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Kayıtlar getirilemedi: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items": deposits,
			"total": total,
		},
	})
}

func ApproveCryptoDeposit(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Geçersiz ID",
		})
		return
	}

	adminUsername := c.GetString("username")
	callerIp := c.ClientIP()

	deposit, err := model.ApproveCryptoDeposit(id, adminUsername, callerIp)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Onaylama başarısız: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Kripto ödemesi başarıyla onaylandı ve %s kullanıcısına bakiye yüklendi.", deposit.Username),
		"data":    deposit,
	})
}

type RejectCryptoDepositRequest struct {
	Reason string `json:"reason"`
}

func RejectCryptoDeposit(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Geçersiz ID",
		})
		return
	}

	var req RejectCryptoDepositRequest
	_ = c.ShouldBindJSON(&req)

	deposit, err := model.RejectCryptoDeposit(id, req.Reason)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Reddetme başarısız: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Kripto ödeme talebi reddedildi.",
		"data":    deposit,
	})
}

func CreatePublicCryptoDonation(c *gin.Context) {
	var req CreateCryptoDepositRequest
	if !isCryptoTopUpEnabled() || !readPaymentRequest(c, &req) || req.Purpose != model.PaymentPurposeDonation {
		paymentAPIError(c, http.StatusBadRequest)
		return
	}
	createManualCryptoDonation(c, req)
}
func GetPublicCryptoDonations(c *gin.Context) {
	query := model.DB.Where("user_id = ? AND purpose = ?", c.GetInt("id"), model.PaymentPurposeDonation)
	if c.GetInt("id") == 0 {
		query = query.Where("guest_key = ?", c.GetString("donation_guest_key"))
	}
	var deposits []model.CryptoDeposit
	if query.Order("id DESC").Limit(20).Find(&deposits).Error != nil {
		paymentAPIError(c, http.StatusServiceUnavailable)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": deposits, "total": len(deposits)}})
}
