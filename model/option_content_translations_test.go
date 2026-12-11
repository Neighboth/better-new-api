package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSettingsWritesRejectInvalidContentBeforePersistence(t *testing.T) {
	previousDB := DB
	DB = nil // Rejection must not require, or write to, a database.
	t.Cleanup(func() { DB = previousDB })
	for _, tc := range []struct{ key, value string }{
		{"NoticeTranslations", `{"tr":{"content":42}}`},
		{"console_setting.faq", `[{"question":"Question","answer":"Answer","translations":{"tr":{"question":42}}}]`},
		{"console_setting.announcements", `[{"content":"Announcement","publishDate":"2026-12-10T00:00:00Z","translations":{"tr":{"publishDate":"2027-01-01"}}}]`},
		{"console_setting.api_info", `[{"url":"https://api.example/v1","route":"Route","description":"Description","color":"blue","translations":{"tr":{"url":"https://other.example"}}}]`},
	} {
		t.Run(tc.key, func(t *testing.T) {
			require.Error(t, UpdateOption(tc.key, tc.value))
			require.Error(t, UpdateOptionsBulk(map[string]string{tc.key: tc.value}))
		})
	}
}
