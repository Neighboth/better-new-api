package discordbot

import (
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeneratedImagePanelPreservesAttachmentInLegacyEmbed(t *testing.T) {
	components := renderEmbed("fixture", embedDescriptor{Kind: "image_ready", Data: map[string]string{"owner": "42", "image": "attachment://generated.png", "model": "fixture"}}, "en")
	embed, _ := extractV1(components)
	require.NotNil(t, embed.Image)
	assert.Equal(t, "attachment://generated.png", embed.Image.URL)
	var gallery bool
	for _, component := range components {
		_, ok := component.(*discordgo.MediaGallery)
		gallery = gallery || ok
	}
	assert.True(t, gallery)
}
