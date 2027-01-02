package discordbot

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/bwmarrin/discordgo"
)

const mediaWizardTTL = 10 * time.Minute

type mediaWizard struct {
	key      string
	input    mediaCommand
	message  string
	expires  time.Time
	revision int
	step     int
	page     int
}

func configuredMediaName(kind string, settings Settings) string {
	if kind == "video" {
		return strings.TrimSpace(settings.VideoModel)
	}
	return strings.TrimSpace(settings.ImageModel)
}

func configuredMediaModels(kind string) []operation_setting.MediaModel {
	p := operation_setting.GetPlaygroundSetting()
	if kind == "video" {
		return p.VideoModelOptions()
	}
	return p.ImageModelOptions()
}

func wizardModels(kind string, settings Settings) []operation_setting.MediaModel {
	models := configuredMediaModels(kind)
	if len(models) == 0 {
		if name := configuredMediaName(kind, settings); name != "" {
			return []operation_setting.MediaModel{{Model: name}}
		}
	}
	return models
}

func (m mediaCommand) needsWizard(settings Settings) bool {
	if m.options.model == "" {
		return true
	}
	model := service.FindMediaModel(m.kind, m.options.model)
	if model == nil {
		return false
	} // validate rejects unknown non-legacy models.
	return (m.video && len(model.Durations) > 0 && !m.options.durationSet) ||
		(len(model.Qualities) > 0 && m.options.quality == "") ||
		(len(model.Ratios) > 0 && m.options.ratio == "") ||
		(len(model.Sizes) > 0 && m.options.size == "")
}

type wizardStep struct {
	name     string
	values   []string
	labels   []string
	selected string
}

func (w *mediaWizard) steps(settings Settings) []wizardStep {
	first := wizardStep{name: "model", selected: w.input.options.model}
	for _, model := range wizardModels(w.input.kind, settings) {
		first.values = append(first.values, model.Model)
		label := strings.TrimSpace(model.DisplayName)
		if label == "" {
			label = modelDisplayName(model.Model)
		}
		first.labels = append(first.labels, label)
	}
	steps := []wizardStep{first}
	model := service.FindMediaModel(w.input.kind, w.input.options.model)
	if model == nil {
		return steps
	}
	images, audio, video := w.input.refCounts()
	effective := service.ResolveEffectiveStudioModel(*model, w.input.options.duration, w.input.options.durationSet, w.input.options.quality, w.input.options.ratio, service.StudioReferenceCounts{Images: images, Audio: audio, Video: video})
	if w.input.video && len(model.Durations) > 0 {
		step := wizardStep{name: "duration"}
		for _, v := range effective.Durations {
			step.values = append(step.values, strconv.Itoa(v))
		}
		if w.input.options.durationSet {
			step.selected = strconv.Itoa(w.input.options.duration)
		}
		steps = append(steps, step)
	}
	if len(model.Qualities) > 0 {
		steps = append(steps, wizardStep{name: "quality", values: effective.Qualities, selected: w.input.options.quality})
	}
	if len(model.Ratios) > 0 {
		steps = append(steps, wizardStep{name: "ratio", values: effective.Ratios, selected: w.input.options.ratio})
	}
	if len(model.Sizes) > 0 {
		steps = append(steps, wizardStep{name: "size", values: model.Sizes, selected: w.input.options.size})
	}
	return steps
}

// Recompute after every choice; conditional rules can invalidate earlier choices.
func (w *mediaWizard) revalidate(settings Settings) {
	for pass := 0; pass < 5; pass++ {
		changed := false
		for _, step := range w.steps(settings) {
			if step.selected == "" || containsStringFold(step.values, step.selected) {
				continue
			}
			changed = true
			switch step.name {
			case "model":
				w.input.options = mediaOptions{}
			case "duration":
				w.input.options.duration = 0
				w.input.options.durationSet = false
				w.input.options.durationInvalid = false
			case "quality":
				w.input.options.quality = ""
			case "ratio":
				w.input.options.ratio = ""
			case "size":
				w.input.options.size = ""
			}
		}
		if !changed {
			break
		}
	}
	if w.step > len(w.steps(settings)) {
		w.step = 0
	}
}

func (w *mediaWizard) panel(settings Settings) []discordgo.MessageComponent {
	lang := w.input.language(settings)
	steps := w.steps(settings)
	id := fmt.Sprintf("dmw:%s:%d:", w.key, w.revision)
	parts := []discordgo.MessageComponent{textDisplay("## " + botText(lang, "wizard.title")), textDisplay(truncateText(w.input.prompt, 700))}
	if w.step < len(steps) {
		step := steps[w.step]
		parts = append(parts, textDisplay(fmt.Sprintf("**%s** · %d/%d", botText(lang, "label."+step.name), w.step+1, len(steps)+1)))
		pages := max(1, (len(step.values)+24)/25)
		w.page = min(max(0, w.page), pages-1)
		options := []discordgo.SelectMenuOption{}
		for n := w.page * 25; n < min(len(step.values), (w.page+1)*25); n++ {
			label := step.values[n]
			if n < len(step.labels) {
				label = step.labels[n]
			}
			options = append(options, discordgo.SelectMenuOption{Label: truncateText(label, 100), Value: step.values[n], Default: strings.EqualFold(step.values[n], step.selected)})
		}
		if len(options) > 0 {
			parts = append(parts, actionRow(discordgo.SelectMenu{CustomID: id + "pick", Placeholder: truncateText(botText(lang, "label."+step.name), 150), Options: options, MaxValues: 1}))
		} else {
			parts = append(parts, textDisplay(botText(lang, "wizard.invalid")))
		}
		if pages > 1 {
			prev := secondaryButton(id+"prevpage", "◀")
			prev.Disabled = w.page == 0
			next := secondaryButton(id+"nextpage", "▶")
			next.Disabled = w.page == pages-1
			parts = append(parts, actionRow(prev, next))
		}
	} else {
		for _, step := range steps {
			parts = append(parts, textDisplay(field(botText(lang, "label."+step.name), step.selected)))
		}
		parts = append(parts, textDisplay(botText(lang, "wizard.review")))
	}
	back := secondaryButton(id+"back", botText(lang, "wizard.back"))
	back.Disabled = w.step == 0
	next := primaryButton(id+"next", botText(lang, "wizard.next"))
	if w.step == len(steps) {
		next = successButton(id+"confirm", botText(lang, "wizard.confirm"))
	} else {
		next.Disabled = steps[w.step].selected == ""
	}
	parts = append(parts, actionRow(back, next, dangerButton(id+"cancel", botText(lang, "wizard.cancel"))))
	return parts
}

func (b *Bot) openMediaWizard(s *discordgo.Session, input mediaCommand, settings Settings) {
	w := &mediaWizard{key: newEmbedKey(), input: input, expires: time.Now().Add(mediaWizardTTL)}
	w.revalidate(settings)
	b.wizardMu.Lock()
	if b.mediaWizards == nil {
		b.mediaWizards = make(map[string]*mediaWizard)
	}
	for key, old := range b.mediaWizards {
		if old.input.user == input.user || !time.Now().Before(old.expires) {
			delete(b.mediaWizards, key)
		}
	}
	if len(b.mediaWizards) >= 256 {
		b.wizardMu.Unlock()
		b.rejectMedia(s, input, settings, newBotError("error.friendly"))
		return
	}
	b.mediaWizards[w.key] = w
	b.wizardMu.Unlock()
	if input.interaction != nil {
		_ = respondPanel(s, input.interaction, textDisplay(botText(input.language(settings), "wizard.title")))
	}
	panel, err := sendPanelReply(s, input.channel, input.reference, w.panel(settings)...)
	b.wizardMu.Lock()
	if err != nil || panel == nil {
		delete(b.mediaWizards, w.key)
		b.wizardMu.Unlock()
		return
	}
	w.message = panel.ID
	b.wizardMu.Unlock()
	go func() {
		timer := time.NewTimer(mediaWizardTTL)
		defer timer.Stop()
		select {
		case <-b.ctx.Done():
			return
		case <-timer.C:
		}
		b.wizardMu.Lock()
		active := b.mediaWizards[w.key] == w
		if active {
			delete(b.mediaWizards, w.key)
		}
		b.wizardMu.Unlock()
		if active {
			_ = editPanelMessage(s, input.channel, panel.ID, textDisplay(botText(input.language(settings), "wizard.expired")))
		}
	}()
}

func (b *Bot) handleMediaWizard(s *discordgo.Session, i *discordgo.InteractionCreate, data discordgo.MessageComponentInteractionData) {
	settings := currentSettings()
	lang := NormalizeBotLanguage(settings.Language)
	parts := strings.Split(data.CustomID, ":")
	if len(parts) != 4 {
		_ = respondPanel(s, i, textDisplay(botText(lang, "wizard.expired")))
		return
	}
	rev, err := strconv.Atoi(parts[2])
	b.wizardMu.Lock()
	w := b.mediaWizards[parts[1]]
	if err != nil || w == nil || !time.Now().Before(w.expires) {
		b.wizardMu.Unlock()
		_ = respondPanel(s, i, textDisplay(botText(lang, "wizard.expired")))
		return
	}
	if interactionUserID(i) != w.input.user || i.ChannelID != w.input.channel || i.GuildID != w.input.guildID() || i.Message == nil || i.Message.ID != w.message {
		b.wizardMu.Unlock()
		_ = respondPanel(s, i, textDisplay(botText(lang, "owner.only")))
		return
	}
	if rev != w.revision {
		b.wizardMu.Unlock()
		_ = respondPanel(s, i, textDisplay(botText(lang, "wizard.stale")))
		return
	}
	w.revalidate(settings)
	steps := w.steps(settings)
	action := parts[3]
	valid := true
	switch action {
	case "cancel":
		delete(b.mediaWizards, w.key)
		b.wizardMu.Unlock()
		_ = replyPanel(s, i, textDisplay(botText(lang, "wizard.cancelled")))
		return
	case "pick":
		if w.step >= len(steps) || len(data.Values) != 1 || !containsStringFold(steps[w.step].values, data.Values[0]) {
			valid = false
			break
		}
		value := data.Values[0]
		switch steps[w.step].name {
		case "model":
			if w.input.options.model != value {
				w.input.options = mediaOptions{model: value}
			}
		case "duration":
			w.input.options.duration, _ = strconv.Atoi(value)
			w.input.options.durationSet = true
			w.input.options.durationInvalid = false
		case "quality":
			w.input.options.quality = value
		case "ratio":
			w.input.options.ratio = value
		case "size":
			w.input.options.size = value
		}
	case "next":
		if w.step >= len(steps) || steps[w.step].selected == "" {
			valid = false
			break
		}
		w.step++
		w.page = 0
	case "back":
		w.step = max(0, w.step-1)
		w.page = 0
	case "nextpage":
		w.page++
	case "prevpage":
		w.page = max(0, w.page-1)
	case "confirm":
		if w.step != len(steps) || w.input.needsWizard(settings) {
			valid = false
			break
		}
		if err := w.input.validate(settings); err != nil {
			valid = false
			break
		}
		input := w.input
		input.wizardConfirmed = true
		input.interaction = nil
		messageID := w.message
		delete(b.mediaWizards, w.key) // consume before releasing the lock or calling a provider
		b.wizardMu.Unlock()
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate})
		defer func() { _ = s.ChannelMessageDelete(input.channel, messageID) }()
		b.generateMedia(s, input, settings)
		return
	default:
		valid = false
	}
	if !valid {
		b.wizardMu.Unlock()
		_ = respondPanel(s, i, textDisplay(botText(lang, "wizard.invalid")))
		return
	}
	w.revalidate(settings)
	w.revision++
	panel := w.panel(settings)
	b.wizardMu.Unlock()
	_ = replyPanel(s, i, panel...)
}
