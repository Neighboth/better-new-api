package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PaymentGatewayConfig struct {
	Provider  string `gorm:"primaryKey;size:32" json:"provider"`
	Envelope  string `gorm:"type:text;not null" json:"-"`
	UpdatedAt int64  `json:"updated_at"`
}

func GetPaymentGatewaySettings(provider string) (setting.PaymentGatewaySettings, error) {
	config := setting.DefaultPaymentGateway(provider)
	var row PaymentGatewayConfig
	err := DB.Where("provider = ?", provider).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return config, nil
	}
	if err != nil {
		return config, err
	}
	plain, err := common.OpenPaymentSecret("gateway:"+provider, row.Envelope)
	if err != nil {
		return config, err
	}
	err = common.Unmarshal(plain, &config)
	if config.Provider != provider {
		return config, errors.New("payment configuration mismatch")
	}
	config.Enabled = config.Configured()
	return config, err
}

func SavePaymentGatewaySettings(config setting.PaymentGatewaySettings) error {
	previous, err := GetPaymentGatewaySettings(config.Provider)
	if err != nil {
		return err
	}
	config.Production = preservePaymentCredentials(config.Production, previous.Production)
	config.Test = preservePaymentCredentials(config.Test, previous.Test)
	config.Enabled = config.Configured()
	if err := config.Validate(); err != nil {
		return err
	}
	plain, err := common.Marshal(config)
	if err != nil {
		return err
	}
	envelope, err := common.SealPaymentSecret("gateway:"+config.Provider, plain)
	if err != nil {
		return err
	}
	row := PaymentGatewayConfig{Provider: config.Provider, Envelope: envelope, UpdatedAt: common.GetTimestamp()}
	return DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "provider"}}, DoUpdates: clause.AssignmentColumns([]string{"envelope", "updated_at"})}).Create(&row).Error
}

func preservePaymentCredentials(next, previous setting.PaymentGatewayProfile) setting.PaymentGatewayProfile {
	if !next.ClearCredentials {
		if next.APIKey == "" {
			next.APIKey = previous.APIKey
		}
		if next.CallbackSecret == "" {
			next.CallbackSecret = previous.CallbackSecret
		}
	}
	next.ClearCredentials, next.APIKeySet, next.CallbackSecretSet = false, false, false
	return next
}
