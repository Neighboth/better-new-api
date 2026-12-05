package model

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
)

// InitTask must keep the model the client chose in the task properties. A
// configured fallback may serve a video task, but the task history (and the
// playground's task matching) has to show the requested model.
func TestInitTaskPrefersRequestedModelName(t *testing.T) {
	info := &relaycommon.RelayInfo{
		UserId:             1,
		UsingGroup:         "default",
		OriginModelName:    "fallback-model",
		RequestedModelName: "selected-model",
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "selected-model",
		},
	}
	info.ChannelId = 10

	task := InitTask(constant.TaskPlatform("1"), info)
	assert.Equal(t, "selected-model", task.Properties.OriginModelName)
	assert.Equal(t, "selected-model", task.Properties.UpstreamModelName)

	// Without a requested-model snapshot (older call paths) the origin model
	// is still the best available label.
	info.RequestedModelName = ""
	task = InitTask(constant.TaskPlatform("1"), info)
	assert.Equal(t, "fallback-model", task.Properties.OriginModelName)
}
