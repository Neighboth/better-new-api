package helper

import (
	"bytes"
	"encoding/binary"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAudioPriceEstimatesAllUploadedMediaTimeAndRejectsOverflow(t *testing.T) {
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	oldPrices, oldUnit := ratio_setting.ModelPrice2JSONString(), common.QuotaPerUnit
	common.QuotaPerUnit = 1_000_000
	t.Cleanup(func() {
		common.QuotaPerUnit = oldUnit
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices))
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"audio-hour":"duration_hour"}`,
		"group_ratio_setting.group_ratio": `{"default":1}`,
	}))
	// A complete, original 8-bit mono PCM fixture at 1 Hz keeps long-media
	// estimation deterministic and small without external encoder dependencies.
	data := make([]byte, 44+7200)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], 1)
	binary.LittleEndian.PutUint32(data[24:28], 1)
	binary.LittleEndian.PutUint32(data[28:32], 1)
	binary.LittleEndian.PutUint16(data[32:34], 1)
	binary.LittleEndian.PutUint16(data[34:36], 8)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:44], 7200)
	for _, tc := range []struct {
		name, price string
		overflow    bool
	}{
		{"two hour reservation", `{"audio-hour":0.02}`, false},
		{"oversized reservation rejected", `{"audio-hour":2000}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(tc.price))
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			file, err := form.CreateFormFile("file", "long.wav")
			require.NoError(t, err)
			_, err = file.Write(data)
			require.NoError(t, err)
			require.NoError(t, form.Close())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", &body)
			c.Request.Header.Set("Content-Type", form.FormDataContentType())
			c.Set("group", "default")
			info := &relaycommon.RelayInfo{OriginModelName: "audio-hour", UserGroup: "default", UsingGroup: "default", RelayMode: relayconstant.RelayModeAudioTranscription}
			price, err := ModelPriceHelper(c, info, 0, &types.TokenCountMeta{})
			assert.Equal(t, 7200.0, info.BillingDurationSeconds)
			if tc.overflow {
				var clamp *common.QuotaClamp
				require.ErrorAs(t, err, &clamp)
				assert.Equal(t, common.QuotaClampOverflow, clamp.Kind)
				assert.Nil(t, info.Billing)
			} else {
				require.NoError(t, err)
				assert.Equal(t, 40000, price.QuotaToPreConsume)
			}
		})
	}
}
