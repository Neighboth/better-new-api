package router

import (
	"io"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func discordClaimMedia(t *testing.T, kind string) (*model.DiscordMedia, string) {
	t.Helper()
	require.NoError(t, model.DB.AutoMigrate(&model.DiscordMedia{}, &model.DiscordMediaFile{}))
	media := &model.DiscordMedia{Kind: kind, DiscordUserID: "99", DiscordUsername: "discord-fixture", BillingUserID: 91, TokenID: 21, ChannelID: "12"}
	claim, err := model.CreateDiscordMedia(media)
	require.NoError(t, err)
	return media, claim
}

func TestDiscordImageClaimIsConsumedBeforeProviderAndCannotReplay(t *testing.T) {
	var submits atomic.Int32
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/jobs":
			if r.Method == http.MethodPost {
				submits.Add(1)
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, `{"id":"job_fixture","status":"queued"}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"job_fixture","status":"done","output":{"url":"/result.png"}}`)
		case "/v1/jobs/job_fixture":
			_, _ = io.WriteString(w, `{"id":"job_fixture","status":"done","output":{"url":"/result.png"}}`)
		case "/result.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = io.WriteString(w, "\x89PNG\r\n\x1a\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	media, claim := discordClaimMedia(t, "image")
	header := [2]string{model.DiscordMediaRelayHeader, claim}
	body := `{"model":"flux-2","prompt":"rain"}`

	first := call("/v1/images/generations", body, header)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	require.EqualValues(t, 1, submits.Load())
	var claimed model.DiscordMedia
	require.NoError(t, model.DB.First(&claimed, "id = ?", media.ID).Error)
	assert.Positive(t, claimed.ClaimedAt)

	second := call("/v1/images/generations", body, header)
	require.Equal(t, http.StatusForbidden, second.Code, second.Body.String())
	assert.EqualValues(t, 1, submits.Load())
}

func TestDiscordVideoClaimBindsPreallocatedTaskAndRejectsReplay(t *testing.T) {
	var submits atomic.Int32
	call := discordMediaRoutes(t, func(w http.ResponseWriter, r *http.Request) {
		submits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"id":"upstream-job","status":"queued"}`)
	})
	media, claim := discordClaimMedia(t, "video")
	header := [2]string{model.DiscordMediaRelayHeader, claim}
	body := `{"model":"seedance-2.0-fast","prompt":"rain under a train"}`

	first := call("/v1/videos", body, header)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	assert.Equal(t, media.TaskID, first.Header().Get("X-New-Api-Task-Id"))
	var task model.Task
	require.NoError(t, model.DB.Where("task_id = ?", media.TaskID).First(&task).Error)
	assert.Equal(t, media.ID, task.PrivateData.DiscordMediaID)

	second := call("/v1/videos", body, header)
	require.Equal(t, http.StatusForbidden, second.Code, second.Body.String())
	assert.EqualValues(t, 1, submits.Load())
}

func TestDiscordClaimRejectsTokenOwnerMismatchBeforeProvider(t *testing.T) {
	var calls atomic.Int32
	call := discordMediaRoutes(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{}`)
	})
	media, claim := discordClaimMedia(t, "video")
	require.NoError(t, model.DB.Model(&model.DiscordMedia{}).Where("id = ?", media.ID).Update("token_id", 999).Error)
	response := call("/v1/videos", `{"model":"seedance-2.0-fast","prompt":"rain"}`, [2]string{model.DiscordMediaRelayHeader, claim})
	require.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
	assert.Zero(t, calls.Load())
}
