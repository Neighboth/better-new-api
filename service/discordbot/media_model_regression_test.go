package discordbot

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
)

func TestMediaHandlersClassifyReferencesUsingExplicitModel(t *testing.T) {
	for _, slash := range []bool{false, true} {
		name := "prefix"
		if slash {
			name = "slash"
		}
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			b, m, _ := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(400) })
			p := operation_setting.GetPlaygroundSetting()
			old := p.ImageModels
			t.Cleanup(func() { p.ImageModels = old })
			p.ImageModels = []operation_setting.MediaModel{
				{Model: "image", ReferenceImage: true, MaxReferenceImages: 1, ReferenceFileLimits: operation_setting.ReferenceFileLimits{AllowedFormats: []string{"jpg"}}},
				{Model: "selected", ReferenceImage: true, MaxReferenceImages: 1, ReferenceFileLimits: operation_setting.ReferenceFileLimits{AllowedFormats: []string{"png"}}},
			}
			b.fetchImage = func(context.Context, string) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\nfixture"))}, nil
			}
			a := &discordgo.MessageAttachment{URL: "https://cdn.discordapp.com/attachments/1/2.png", ContentType: "image/png"}
			if slash {
				data := discordgo.ApplicationCommandInteractionData{Name: "imagine", Options: []*discordgo.ApplicationCommandInteractionDataOption{
					{Name: "prompt", Type: discordgo.ApplicationCommandOptionString, Value: "sea"},
					{Name: "model", Type: discordgo.ApplicationCommandOptionString, Value: "selected"},
					{Name: "reference", Type: discordgo.ApplicationCommandOptionAttachment, Value: "2"},
				}, Resolved: &discordgo.ApplicationCommandInteractionDataResolved{Attachments: map[string]*discordgo.MessageAttachment{"2": a}}}
				b.HandleInteraction(b.Session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{Type: discordgo.InteractionApplicationCommand, ID: "42", AppID: "7", Token: "fixture", ChannelID: m.ChannelID, GuildID: m.GuildID, Member: &discordgo.Member{User: m.Author}, Data: data}})
			} else {
				m.Content = "!imagine sea --model selected"
				m.Attachments = []*discordgo.MessageAttachment{a}
				b.messageCreate(b.Session, m)
			}
			assert.EqualValues(t, 1, calls.Load(), "the selected model accepts PNG even though the default rejects it")
		})
	}
}

func TestMediaHandlerRejectsReferencesWhenSelectedModelDisablesCapability(t *testing.T) {
	var calls atomic.Int32
	b, m, _ := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(400) })
	p := operation_setting.GetPlaygroundSetting()
	old := p.VideoModels
	t.Cleanup(func() { p.VideoModels = old })
	p.VideoModels = []operation_setting.MediaModel{{Model: "video", MaxReferenceImages: 1}}
	b.fetchImage = func(context.Context, string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\nfixture"))}, nil
	}
	m.Content = "!video sea --model video"
	m.Attachments = []*discordgo.MessageAttachment{{URL: "https://cdn.discordapp.com/attachments/1/2.png", ContentType: "image/png"}}
	b.messageCreate(b.Session, m)
	assert.Zero(t, calls.Load(), "a reference count limit does not enable the reference capability")
}
