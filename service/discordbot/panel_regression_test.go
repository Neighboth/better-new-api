package discordbot

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type panelColorPayload struct {
	Components []struct {
		Type        int  `json:"type"`
		AccentColor *int `json:"accent_color"`
	} `json:"components"`
	Embeds []*discordgo.MessageEmbed `json:"embeds"`
	Data   *panelColorPayload        `json:"data"`
}

func TestMentionGreetingAcceptsOwnedRepliesOutsideChatChannel(t *testing.T) {
	var messages [][]chatMessage
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []chatMessage `json:"messages"`
		}
		require.NoError(t, common.DecodeJson(r.Body, &body))
		messages = append(messages, body.Messages[1:])
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"answer"}}]}`)
	})
	settings := chatSettings()
	settings.ChatChannelID = "another-channel"
	setCurrentSettings(settings)
	m.Content = "<@7>"
	b.messageCreate(b.Session, m)
	require.Len(t, *replies, 1)
	require.Empty(t, messages, "a bare mention must not call the provider")
	m.Content = "help with this"
	m.MessageReference = &discordgo.MessageReference{MessageID: "21", ChannelID: "12", GuildID: "23"}
	m.ReferencedMessage = &discordgo.Message{ID: "21", Author: &discordgo.User{ID: "7", Bot: true}}
	m.Author.ID = "9"
	b.messageCreate(b.Session, m)
	require.Empty(t, messages, "another user cannot continue the greeting's branch")
	m.Author.ID = "8"
	b.messageCreate(b.Session, m)
	require.Equal(t, [][]chatMessage{{{Role: "user", Content: "help with this"}}}, messages)
	b.resetHistory("8", "12")
	b.messageCreate(b.Session, m)
	assert.Len(t, messages, 1, "reset invalidates the greeting reply branch")
}

func TestMentionGreetingDoesNotRestoreBranchAfterConcurrentReset(t *testing.T) {
	b, m, _ := discordRelayFixture(t, func(http.ResponseWriter, *http.Request) {
		t.Error("a greeting must not relay")
	})
	chatSettings()
	rest := b.Session.Client.Transport.(discordREST)
	base := rest.base
	rest.base = discordTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/messages") {
			b.resetHistory(m.Author.ID, m.ChannelID)
		}
		return base.RoundTrip(r)
	})
	b.Session.Client.Transport = rest
	m.Content = "<@7>"
	b.messageCreate(b.Session, m)
	m.MessageReference = &discordgo.MessageReference{MessageID: "21", ChannelID: "12", GuildID: "23"}
	_, ok := b.replyBranch(m.Message, "7")
	assert.False(t, ok)
}

func TestMentionGreetingStartsWithWarmLocalizedHello(t *testing.T) {
	for lang, hello := range map[string]string{
		"en": "Hello 🙂", "tr": "Merhaba 🙂", "fr": "Bonjour 🙂", "ru": "Здравствуйте 🙂",
		"zh": "您好 🙂", "zh-TW": "您好 🙂", "ja": "こんにちは 🙂", "vi": "Xin chào 🙂",
	} {
		t.Run(lang, func(t *testing.T) {
			assert.True(t, strings.HasPrefix(botText(lang, "chat.greeting"), hello))
		})
	}
}

func TestFailurePanelsKeepRedAcrossLanguageChangesAndLegacyFallback(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "components-v2"
		if legacy {
			name = "legacy-embed"
		}
		t.Run(name, func(t *testing.T) {
			var payloads []panelColorPayload
			b := instructionBot(t, 0, func(r *http.Request) (int, string) {
				var payload panelColorPayload
				require.NoError(t, common.DecodeJson(r.Body, &payload))
				panel := &payload
				if payload.Data != nil {
					panel = payload.Data
				}
				if legacy && len(panel.Components) > 0 && panel.Components[0].Type == int(discordgo.ContainerComponent) {
					return http.StatusBadRequest, `{}`
				}
				payloads = append(payloads, *panel)
				return http.StatusOK, `{"id":"21","channel_id":"12"}`
			})
			settings := currentSettings()
			settings.EmbedColor = 0x123456
			setCurrentSettings(settings)
			for _, desc := range []embedDescriptor{
				{Kind: "image_failed", Data: map[string]string{"owner": "8"}},
				{Kind: "video_failed", Data: map[string]string{"owner": "8"}},
				{Kind: "msg", Data: map[string]string{"msg": "error.friendly"}},
				{Kind: "msg", Data: map[string]string{"msg": "error.models_failed"}},
			} {
				key := registerEmbed(desc.Kind, desc.Data)
				_, err := sendPanelReply(b.Session, "12", nil, renderEmbed(key, desc, "en")...)
				require.NoError(t, err)
				b.handleLanguageComponent(b.Session, componentInteraction("8", "12", "23", languagePickPrefix+key, []string{"tr"}), languagePickPrefix+key)
			}
			require.Len(t, payloads, 8)
			for _, payload := range payloads {
				if legacy {
					require.Len(t, payload.Embeds, 1)
					assert.Equal(t, 0xED4245, payload.Embeds[0].Color)
					continue
				}
				require.Len(t, payload.Components, 1)
				require.NotNil(t, payload.Components[0].AccentColor)
				assert.Equal(t, 0xED4245, *payload.Components[0].AccentColor)
			}
		})
	}
}

func TestMediaFailureReplacesProcessingPanelAndCleansFailedReplacement(t *testing.T) {
	for _, command := range []string{"!imagine blue --model image", "!video blue --model video"} {
		t.Run(command, func(t *testing.T) {
			for _, mode := range []string{"edit", "replacement", "failed-replacement"} {
				t.Run(mode, func(t *testing.T) {
					b, m, _ := discordRelayFixture(t, func(w http.ResponseWriter, _ *http.Request) {
						w.WriteHeader(http.StatusForbidden)
					})
					m.Content = command
					var sends, edits, deletes int
					var terminal panelColorPayload
					rest := b.Session.Client.Transport.(discordREST)
					base := rest.base
					rest.base = discordTransport(func(r *http.Request) (*http.Response, error) {
						if strings.Contains(r.URL.Path, "/messages") {
							data, err := io.ReadAll(r.Body)
							require.NoError(t, err)
							r.Body = io.NopCloser(bytes.NewReader(data))
							status := http.StatusOK
							switch r.Method {
							case http.MethodPost:
								sends++
								if sends > 1 && mode == "failed-replacement" {
									status = http.StatusForbidden
								}
							case http.MethodPatch:
								edits++
								require.NoError(t, common.Unmarshal(data, &terminal))
								if mode != "edit" {
									status = http.StatusForbidden
								}
							case http.MethodDelete:
								deletes++
							}
							if status != http.StatusOK {
								return &http.Response{Request: r, StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
							}
						}
						return base.RoundTrip(r)
					})
					b.Session.Client.Transport = rest
					b.handleCommand(b.Session, m, currentSettings())
					require.Positive(t, edits, "the processing message must be edited before sending a separate failure")
					if mode == "edit" {
						assert.Equal(t, 1, sends)
						assert.Zero(t, deletes, "the edited failure must remain visible")
						require.Len(t, terminal.Components, 1)
						require.NotNil(t, terminal.Components[0].AccentColor)
						assert.Equal(t, 0xED4245, *terminal.Components[0].AccentColor)
						return
					}
					assert.Greater(t, sends, 1)
					assert.Equal(t, 1, deletes, "the stale processing message must be removed even if replacement delivery fails")
				})
			}
		})
	}
}

func TestMediaWizardRemovesProcessingSetupAfterFailedGeneration(t *testing.T) {
	b, m, replies := discordRelayFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})
	wizardCatalog(t)
	var deleted []string
	rest := b.Session.Client.Transport.(discordREST)
	base := rest.base
	rest.base = discordTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodDelete {
			deleted = append(deleted, r.URL.Path)
		}
		return base.RoundTrip(r)
	})
	b.Session.Client.Transport = rest
	m.Content = "sea"
	b.messageCreate(b.Session, m)
	wizardReview(t, b, replies)
	wizardClick(t, b, replies, "confirm", "8")
	assert.Contains(t, deleted, "/api/v9/channels/12/messages/21")
	assert.NotContains(t, deleted, "/api/v9/channels/12/messages/22", "the final failure panel remains visible")
}

func TestSlashImageFailureUpdatesOriginalOrCleansItAfterReplacementFailure(t *testing.T) {
	for _, mode := range []string{"edit", "replacement", "failed-replacement"} {
		t.Run(mode, func(t *testing.T) {
			b, m, _ := discordRelayFixture(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusForbidden)
			})
			var edits, replacements, deletes int
			rest := b.Session.Client.Transport.(discordREST)
			base := rest.base
			rest.base = discordTransport(func(r *http.Request) (*http.Response, error) {
				status := http.StatusOK
				if strings.HasSuffix(r.URL.Path, "/messages/@original") {
					switch r.Method {
					case http.MethodPatch:
						edits++
						data, err := io.ReadAll(r.Body)
						require.NoError(t, err)
						r.Body = io.NopCloser(bytes.NewReader(data))
						var panel panelColorPayload
						require.NoError(t, common.Unmarshal(data, &panel))
						require.Len(t, panel.Embeds, 1)
						assert.Equal(t, 0xED4245, panel.Embeds[0].Color)
						if mode != "edit" {
							status = http.StatusForbidden
						}
					case http.MethodDelete:
						deletes++
					}
				} else if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/webhooks/") {
					replacements++
					if mode == "failed-replacement" {
						status = http.StatusForbidden
					}
				}
				if status != http.StatusOK {
					return &http.Response{Request: r, StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
				}
				return base.RoundTrip(r)
			})
			b.Session.Client.Transport = rest
			b.HandleInteraction(b.Session, &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
				Type: discordgo.InteractionApplicationCommand, ID: "42", AppID: "7", Token: "fixture",
				ChannelID: m.ChannelID, GuildID: m.GuildID, Member: &discordgo.Member{User: m.Author},
				Data: discordgo.ApplicationCommandInteractionData{Name: "imagine", Options: []*discordgo.ApplicationCommandInteractionDataOption{
					{Name: "prompt", Type: discordgo.ApplicationCommandOptionString, Value: "blue"},
					{Name: "model", Type: discordgo.ApplicationCommandOptionString, Value: "image"},
				}},
			}})
			require.Equal(t, 1, edits)
			if mode == "edit" {
				assert.Zero(t, replacements)
				assert.Zero(t, deletes)
				return
			}
			assert.Equal(t, 1, replacements)
			assert.Equal(t, 1, deletes)
		})
	}
}
