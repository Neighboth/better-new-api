package console_setting

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestContentTranslationsRespectExistingFieldBounds(t *testing.T) {
	for _, tc := range []struct {
		kind  string
		base  map[string]interface{}
		field string
		limit int
	}{
		{"FAQ", map[string]interface{}{"question": "Original question", "answer": "Original answer"}, "answer", 1000},
		{"Announcements", map[string]interface{}{"content": "Original content", "publishDate": "2026-12-10T00:00:00Z"}, "content", 500},
		{"ApiInfo", map[string]interface{}{"url": "https://api.example/v1", "route": "Original route", "description": "Original description", "color": "blue"}, "description", 200},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			data, err := common.Marshal([]interface{}{tc.base})
			require.NoError(t, err)
			require.NoError(t, ValidateConsoleSettings(string(data), tc.kind), "legacy content must remain valid")
			tc.base["translations"] = map[string]interface{}{"tr": map[string]string{tc.field: strings.Repeat("ş", tc.limit)}}
			data, err = common.Marshal([]interface{}{tc.base})
			require.NoError(t, err)
			require.NoError(t, ValidateConsoleSettings(string(data), tc.kind))
			tc.base["translations"] = map[string]interface{}{"tr": map[string]string{tc.field: strings.Repeat("ş", tc.limit+1)}}
			data, err = common.Marshal([]interface{}{tc.base})
			require.NoError(t, err)
			assert.Error(t, ValidateConsoleSettings(string(data), tc.kind), "translated fields cannot bypass existing content limits")
		})
	}
}

func TestContentTranslationsRejectMalformedMapsAndAPIURLOverrides(t *testing.T) {
	for _, translations := range []string{`[]`, `{"tr":null}`, `{"tr":{"question":42}}`, `{"unknown":{"question":"text"}}`, `{"tr":{"url":"https://elsewhere.example"}}`} {
		t.Run(translations, func(t *testing.T) {
			err := ValidateConsoleSettings(`[{"question":"Question","answer":"Answer","translations":`+translations+`}]`, "FAQ")
			assert.Error(t, err)
		})
	}
	assert.Error(t, ValidateConsoleSettings(`[{"url":"https://api.example/v1","route":"Route","description":"Description","color":"blue","translations":{"tr":{"route":"<script>bad</script>"}}}]`, "ApiInfo"))
}

func TestNoticeTranslationsValidateLocaleFieldsAndLength(t *testing.T) {
	for _, value := range []string{`[]`, `{"tr":null}`, `{"tr":{"content":42}}`, `{"unknown":{"content":"notice"}}`, `{"tr":{"url":"https://other.example"}}`, `{"tr":{"content":"` + strings.Repeat("ş", 65537) + `"}}`} {
		_, err := ParseNoticeTranslations(value)
		require.Error(t, err)
	}
	for _, value := range []string{"", `{}`} {
		translations, err := ParseNoticeTranslations(value)
		require.NoError(t, err)
		assert.Empty(t, translations)
	}
	translations, err := ParseNoticeTranslations(`{"tr":{"content":"Türkçe bildirim"},"zh-TW":{"content":"繁體中文公告"}}`)
	require.NoError(t, err)
	assert.Equal(t, "Türkçe bildirim", translations["tr"]["content"])
	assert.Equal(t, "繁體中文公告", translations["zh-TW"]["content"])
}
