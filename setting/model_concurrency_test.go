package setting

import (
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGlobalModelConcurrencyConfigValidation(t *testing.T) {
	original := GetModelRequestConcurrency()
	t.Cleanup(func() { require.NoError(t, UpdateModelRequestConcurrency(strconv.Itoa(original))) })
	for _, limit := range []int{0, 1, 100000} {
		require.NoError(t, UpdateModelRequestConcurrency(strconv.Itoa(limit)))
		assert.Equal(t, limit, GetModelRequestConcurrency())
	}
	for _, raw := range []string{"", "-1", "100001", "1.5", "null", "true", "9999999999999999999999999"} {
		assert.Error(t, UpdateModelRequestConcurrency(raw))
		assert.Equal(t, 100000, GetModelRequestConcurrency(), "invalid updates preserve the active limit")
	}
}

func TestModelConcurrencyConfigValidation(t *testing.T) {
	original := ModelRequestConcurrencyGroup2JSONString()
	originalDefault := GetModelRequestConcurrency()
	t.Cleanup(func() { require.NoError(t, UpdateModelRequestConcurrency(strconv.Itoa(originalDefault))) })
	require.NoError(t, UpdateModelRequestConcurrency("7"))
	t.Cleanup(func() { require.NoError(t, UpdateModelRequestConcurrencyGroup(original)) })
	require.NoError(t, UpdateModelRequestConcurrencyGroup(`{"default":2,"unlimited":0,"maximum":100000}`))
	assert.Equal(t, 2, GetGroupConcurrencyLimit("default"))
	assert.Zero(t, GetGroupConcurrencyLimit("unlimited"))
	assert.Equal(t, 7, GetGroupConcurrencyLimit("missing"))
	assert.Equal(t, 100000, GetGroupConcurrencyLimit("maximum"))

	for _, raw := range []string{
		`null`, `[]`, ``, `{"default":null}`, `{"default":-1}`,
		`{"default":100001}`, `{"default":1.5}`, `{"default":"2"}`,
		`{"default":true}`, `{"":1}`, `{"   ":1}`,
		`{"` + strings.Repeat("a", 192) + `":1}`,
	} {
		t.Run(raw, func(t *testing.T) {
			assert.Error(t, CheckModelRequestConcurrencyGroup(raw))
			assert.Error(t, UpdateModelRequestConcurrencyGroup(raw))
			assert.Equal(t, 2, GetGroupConcurrencyLimit("default"), "an invalid update must preserve existing limits")
		})
	}

	var stored map[string]int
	require.NoError(t, common.UnmarshalJsonStr(ModelRequestConcurrencyGroup2JSONString(), &stored))
	assert.Equal(t, map[string]int{"default": 2, "unlimited": 0, "maximum": 100000}, stored)
	require.NoError(t, UpdateModelRequestConcurrencyGroup(`{}`))
	assert.Equal(t, 7, GetGroupConcurrencyLimit("default"), "removing a group restores its configured default")
}
