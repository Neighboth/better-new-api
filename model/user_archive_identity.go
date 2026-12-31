package model

import "gorm.io/gorm"

// MigrateArchivedUsernames releases legacy deleted login names, keeping only
// names actually stored in the database. A legacy suffixed name is preserved
// verbatim: its original (possibly truncated) value cannot be reconstructed.
// Run after AutoMigrate(User); the username column must be nullable.
func MigrateArchivedUsernames(db *gorm.DB) error {
	return db.Unscoped().Model(&User{}).
		Where("deleted_at IS NOT NULL AND username IS NOT NULL").
		Updates(map[string]any{
			"archived_username": gorm.Expr("COALESCE(NULLIF(archived_username, ''), username)"),
			"username":          nil,
		}).Error
}
