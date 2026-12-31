package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func startupMigrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	previous, dialect := DB, common.MainDatabaseType()
	DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		DB = previous
		common.SetMainDatabaseType(dialect)
		require.NoError(t, conn.Close())
	})
	return db
}

func TestStartupMigrationsPreserveLegacyAccountAndPaymentState(t *testing.T) {
	for _, path := range []struct {
		name    string
		migrate func() error
	}{{"normal", migrateDB}, {"fast", migrateDBFast}} {
		t.Run(path.name, func(t *testing.T) {
			db := startupMigrationDB(t)
			require.NoError(t, db.AutoMigrate(&User{}, &Redemption{}))
			user := User{Username: "archived-owner", AffCode: "original"}
			require.NoError(t, db.Create(&user).Error)
			require.NoError(t, db.Delete(&user).Error)
			code := Redemption{Key: "old-code", Status: common.RedemptionCodeStatusUsed, UsedUserId: user.Id, RedeemedTime: 123}
			require.NoError(t, db.Create(&code).Error)
			require.NoError(t, path.migrate())
			job := DeepgramAsyncJob{JobID: "async-startup", UserId: 7, TokenId: 8, ModelName: "nova-3", CallbackTokenHash: "token-digest", CallbackSecretHash: "secret-digest"}
			require.NoError(t, CreateDeepgramAsyncJob(&job))
			require.NoError(t, InsertPerfTelemetry(t.Context(), []PerfTelemetry{{
				ID: "startup-hour", Model: "chat", Group: "auto", BucketTs: 3600,
				Counters: TelemetryCounters{Requests: 12, Failed: 3},
			}}))
			for _, row := range []any{&PaymentGatewayConfig{}, &PaymentOrder{}, &PaymentReceipt{}, &ModelDonation{}, &DiscordMedia{}, &DiscordMediaFile{}, &SuspiciousClusterAction{}, &MailCampaign{}, &UserBalancePackage{}} {
				assert.Truef(t, db.Migrator().HasTable(row), "startup table for %T", row)
			}
			require.NoError(t, db.Create(&User{Username: "archived-owner", AffCode: "replacement"}).Error, "the old login name must be reusable")
			require.NoError(t, path.migrate(), "restart")
			persistedJob, err := GetDeepgramAsyncJobForUser(job.JobID, job.UserId)
			require.NoError(t, err)
			assert.Equal(t, DeepgramAsyncJobPending, persistedJob.Status)
			assert.Equal(t, 8, persistedJob.TokenId)
			_, err = GetDeepgramAsyncJobForUser(job.JobID, 9)
			assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
			rows, err := GetPerfTelemetry(t.Context(), "chat", []string{"auto"}, 3600, 7200)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, int64(12), rows[0].Counters.Requests)
			assert.Equal(t, int64(3), rows[0].Counters.Failed)
			var archived User
			require.NoError(t, db.Unscoped().Where("id = ? AND username IS NULL", user.Id).First(&archived).Error)
			assert.Equal(t, "archived-owner", archived.ArchivedUsername)
			var usages []RedemptionUsage
			require.NoError(t, db.Where("redemption_id = ?", code.Id).Find(&usages).Error)
			require.Len(t, usages, 1)
			assert.Equal(t, user.Id, usages[0].UserID)
			assert.Equal(t, int64(123), usages[0].RedeemedAt)
			require.NoError(t, db.First(&code, code.Id).Error)
			assert.Equal(t, int64(1), code.UsedCount)
		})
	}
}

func TestStartupFastMigrationRejectsIncompatibleLedger(t *testing.T) {
	db := startupMigrationDB(t)
	require.NoError(t, db.Exec("CREATE TABLE redemption_usages (id integer primary key, redemption_id integer NOT NULL, user_id integer NOT NULL)").Error)
	require.NoError(t, db.Exec("INSERT INTO redemption_usages (redemption_id, user_id) VALUES (1,2), (1,2)").Error)
	require.Error(t, migrateDBFast(), "a non-unique ledger cannot safely enforce one use per account")
}
