package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPricingNavigationFollowsConfiguredStudioAndHiddenModels(t *testing.T) {
	settings := operation_setting.PlaygroundSetting{
		StudioEnabled: true, ImageEnabled: true, VideoEnabled: false,
		ImageModel: "legacy-image", VideoModels: []operation_setting.MediaModel{{Model: "movie"}},
		PlaygroundHiddenModels: []string{" hidden "},
	}
	catalog := []model.Pricing{
		{ModelName: "legacy-image"}, {ModelName: "movie"}, {ModelName: "hidden"},
		{ModelName: "chat", InputModalities: []string{"image"}, OutputModalities: []string{"text"}},
		{ModelName: "unlisted", OutputModalities: []string{"image"}},
		{ModelName: "embed", SupportedEndpointTypes: []constant.EndpointType{constant.EndpointTypeEmbeddings}},
		{ModelName: "agent", AgentOnly: true},
	}
	for _, tc := range []struct {
		studio, image, video bool
		want                 []string
	}{
		{true, true, false, []string{"studio", "", "", "playground", "", "", ""}},
		{true, false, true, []string{"", "studio", "", "playground", "", "", ""}},
		{false, true, true, []string{"", "", "", "playground", "", "", ""}},
	} {
		settings.StudioEnabled, settings.ImageEnabled, settings.VideoEnabled = tc.studio, tc.image, tc.video
		result := applyPricingNavigation(catalog, &settings)
		body, err := common.Marshal(result)
		require.NoError(t, err)
		var rows []struct {
			Target *string `json:"try_target"`
		}
		require.NoError(t, common.Unmarshal(body, &rows))
		require.Len(t, rows, len(tc.want))
		for i, row := range rows {
			require.NotNil(t, row.Target, "unavailable models need an explicit empty target")
			assert.Equal(t, tc.want[i], *row.Target, catalog[i].ModelName)
			assert.Empty(t, catalog[i].TryTarget, "cached catalogue must not retain per-request settings")
		}
	}
}
