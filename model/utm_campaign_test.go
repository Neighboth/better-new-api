package model

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTrackUTMCampaignSanitizesAndRejectsXSS(t *testing.T) {
	origDB := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&UTMCampaign{}))
	DB = db
	defer func() { DB = origDB }()

	xssCases := []string{
		`<script>alert(1)</script>`,
		`"><img src=x onerror=alert(1)>`,
		`javascript:alert(document.cookie)`,
		`' onclick='alert(1)`,
		`<svg/onload=alert(1)>`,
		"data:text/html,<script>alert(1)</script>",
	}

	for _, payload := range xssCases {
		row, trackErr := TrackUTMCampaign(payload, "", "", "", "")
		if trackErr == nil && row != nil {
			assert.NotContains(t, row.UtmSource, "<")
			assert.NotContains(t, row.UtmSource, ">")
			assert.NotContains(t, row.UtmSource, `"`)
			assert.NotContains(t, row.UtmSource, `'`)
			assert.NotContains(t, strings.ToLower(row.UtmSource), "javascript:")
			assert.NotContains(t, strings.ToLower(row.UtmSource), "onerror=")
			assert.NotContains(t, strings.ToLower(row.UtmSource), "onload=")
		} else {
			require.Error(t, trackErr)
		}
	}

	// Valid UTM parameters must still work and preserve Unicode without corrupting UTF-8
	validRow, err := TrackUTMCampaign("google", "cpc", "yaz_kampanyası_2026", "ai-api", "banner_1")
	require.NoError(t, err)
	require.NotNil(t, validRow)
	assert.Equal(t, "google", validRow.UtmSource)
	assert.Equal(t, "yaz_kampanyası_2026", validRow.UtmCampaign)
}
