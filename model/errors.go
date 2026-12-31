package model

import "errors"

// Common errors
var (
	ErrDatabase = errors.New("database error")
)

// User auth errors
var (
	ErrInvalidCredentials   = errors.New("invalid credentials")
	ErrUserEmptyCredentials = errors.New("empty credentials")
	ErrEmailAlreadyTaken    = errors.New("email already taken")
	ErrEmailNotFound        = errors.New("email not found")
	ErrEmailAmbiguous       = errors.New("email matches multiple users")
)

// Token auth errors
var (
	ErrTokenNotProvided = errors.New("token not provided")
	ErrTokenInvalid     = errors.New("token invalid")
)

// Redemption errors
var (
	ErrRedeemFailed        = errors.New("redeem.failed")
	ErrRedeemKeyInvalid    = errors.New("redeem.invalid_code")
	ErrRedeemKeyUsed       = errors.New("redeem.code_used")
	ErrRedeemKeyExpired    = errors.New("redeem.code_expired")
	ErrRedeemInvalidAmount = errors.New("redeem.invalid_amount")
	ErrRedeemBalanceLimit  = errors.New("redeem.balance_limit")
	ErrRedeemLimitReached  = errors.New("redemption code usage limit reached")
	ErrRedeemAlreadyUsed   = errors.New("you have already used this redemption code")
)

// 2FA errors
var ErrTwoFANotEnabled = errors.New("2fa not enabled")
var ErrTwoFAAlreadyEnabled = errors.New("2fa already enabled")
