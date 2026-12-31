package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

const MaxPromptModelSystemPromptBytes = 2 * 1024 * 1024

var ErrPromptModelSystemPromptTooLong = errors.New("Prompt model system prompt exceeds the 2 MiB UTF-8 limit.")

// MigratePromptModelStorage widens existing MySQL TEXT columns without rewriting
// SQLite/PostgreSQL TEXT columns. It is safe to run repeatedly during startup.
// The unbounded string field uses LONGTEXT on MySQL and TEXT on the other DBs.
func MigratePromptModelStorage(db *gorm.DB) error {
	if db == nil || !db.Migrator().HasTable(&Model{}) {
		return nil
	}
	if !db.Migrator().HasColumn(&Model{}, "PromptModelSystemPrompt") {
		return db.Migrator().AddColumn(&Model{}, "PromptModelSystemPrompt")
	}
	if db.Dialector.Name() != "mysql" {
		return nil
	}
	columns, err := db.Migrator().ColumnTypes(&Model{})
	if err != nil {
		return err
	}
	for _, column := range columns {
		if column.Name() == "prompt_model_system_prompt" {
			if strings.EqualFold(column.DatabaseTypeName(), "longtext") {
				return nil
			}
			return db.Migrator().AlterColumn(&Model{}, "PromptModelSystemPrompt")
		}
	}
	return errors.New("prompt model system prompt column was not found during migration")
}
