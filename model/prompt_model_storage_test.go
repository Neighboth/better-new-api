package model

import (
	"os"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPromptModelStorageSupportsLongPromptsOnEveryDialect(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dialect gorm.Dialector
		want    string
	}{
		{"sqlite", sqlite.Open(":memory:"), "text"},
		{"mysql", mysql.New(mysql.Config{DSN: "fixture:fixture@tcp(127.0.0.1:1)/fixture", SkipInitializeWithVersion: true}), "longtext"},
		{"postgres", postgres.Open("postgres://fixture:fixture@127.0.0.1:1/fixture?sslmode=disable"), "text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(tc.dialect, &gorm.Config{DisableAutomaticPing: true})
			require.NoError(t, err)
			statement := &gorm.Statement{DB: db}
			require.NoError(t, statement.Parse(&Model{}))
			field := statement.Schema.LookUpField("PromptModelSystemPrompt")
			require.NotNil(t, field)
			assert.Equal(t, tc.want, db.Migrator().FullDataTypeOf(field).SQL, "the MySQL TEXT cap must not return in fresh or existing schema migration")
		})
	}
}

type previousPromptModelStorage struct {
	Id                      int
	PromptModelSystemPrompt string `gorm:"type:text"`
}

func (previousPromptModelStorage) TableName() string { return "models" }

func TestPromptModelStorageMigrationPreservesTextAndIsIdempotent(t *testing.T) {
	for _, tc := range []struct {
		name, env string
		open      func(string) gorm.Dialector
	}{
		{"sqlite", "", func(string) gorm.Dialector { return sqlite.Open(":memory:") }},
		{"mysql", "TEST_MYSQL_DSN", mysql.Open},
		{"postgres", "TEST_POSTGRES_DSN", postgres.Open},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if tc.env != "" && strings.TrimSpace(dsn) == "" {
				t.Skip(tc.env + " not configured; requires a disposable database")
			}
			db, err := gorm.Open(tc.open(dsn), &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { _ = sqlDB.Close() })
			// A private table keeps the test away from any existing model catalogue.
			db = db.Scopes(func(tx *gorm.DB) *gorm.DB { return tx.Table("round6_prompt_storage") })
			require.False(t, db.Migrator().HasTable(&previousPromptModelStorage{}), "use an empty disposable fixture table")
			require.NoError(t, db.AutoMigrate(&previousPromptModelStorage{}))
			require.True(t, db.Session(&gorm.Session{NewDB: true}).Migrator().HasTable("round6_prompt_storage"), "migration fixtures must use their private table")
			require.False(t, db.Session(&gorm.Session{NewDB: true}).Migrator().HasTable("models"), "the real model catalogue must remain untouched")
			t.Cleanup(func() { _ = db.Migrator().DropTable(&previousPromptModelStorage{}) })
			legacy := previousPromptModelStorage{PromptModelSystemPrompt: " \nTürkçe 日本語 🧭\t"}
			require.NoError(t, db.Create(&legacy).Error)
			require.NoError(t, MigratePromptModelStorage(db))
			require.NoError(t, MigratePromptModelStorage(db))
			require.False(t, db.Session(&gorm.Session{NewDB: true}).Migrator().HasTable("models"))
			var saved previousPromptModelStorage
			require.NoError(t, db.First(&saved, legacy.Id).Error)
			assert.Equal(t, legacy.PromptModelSystemPrompt, saved.PromptModelSystemPrompt)
			longText := strings.Repeat("界 🧭", 30000)
			require.NoError(t, db.Model(&previousPromptModelStorage{}).Where("id = ?", legacy.Id).Update("prompt_model_system_prompt", longText).Error)
			require.NoError(t, db.First(&saved, legacy.Id).Error)
			assert.Equal(t, longText, saved.PromptModelSystemPrompt)
		})
	}
}
