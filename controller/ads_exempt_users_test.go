package controller

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestAdsExemptUsersDoNotExemptOtherOrAnonymousUsers(t *testing.T) {
	oldOptions := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = oldOptions })
	common.OptionMap["AdsExemptGroups"] = ""
	common.OptionMap["AdsExemptUsers"] = "[42]"
	for _, uid := range []int{42, 7, 0} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("id", uid)
		assert.Equal(t, uid == 42, isCallerExemptFromAds(c))
	}
}
