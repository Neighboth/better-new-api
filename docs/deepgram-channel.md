# Deepgram channel

## Implemented scope

Select **DeepGram** as the channel type. The default base URL is
`https://api.deepgram.com`; a base ending in `/v1` is also accepted. Store a
Deepgram API key, without an authorization prefix. Requests use `Authorization:
Token <key>`, not OpenAI Bearer authentication. The channel editor's upstream
fetch action returns the adapter's built-in model list; it is not a live account
entitlement check. Custom model IDs and ordinary channel model mappings remain
available. The icon is the official Deepgram SVG (source recorded in the asset).

The adapter implements synchronous prerecorded speech recognition and REST
speech synthesis, not the entire Deepgram product catalogue:

| Gateway endpoint | Deepgram endpoint | Body |
| --- | --- | --- |
| `POST /v1/audio/transcriptions` | `POST /v1/listen` | One nonempty uploaded `file`, forwarded as raw audio bytes |
| `POST /v1/audio/speech` | `POST /v1/speak` | JSON `{"text":"<input>"}` |

The selected/mapped channel model is authoritative. A client query parameter
cannot substitute a different model. TTS voice selection uses that model ID
(for example `aura-2-thalia-en`), not the OpenAI `voice` field.

## Recognition options and output

Supported native query options are `language`, `language_hint`, `punctuate`,
`diarize`, `diarize_model`, `smart_format`, `profanity_filter`, `utterances`,
`utt_split`, `paragraphs`, `summarize`, `detect_language`, `encoding`,
`sample_rate`, `channels`, `multichannel`, `custom_topic`, `custom_topic_mode`,
`topics`, `intents`, `custom_intent`, `custom_intent_mode`, `sentiment`, `redact`,
`redact_usage`, `replace`, `search`, `keywords`, `keyterm`, `extra`, `mip_opt_out`,
`tag`, `dictation`, `filler_words`, `measurements`, `numerals`, `detect_entities`,
and `version`. The same allowlist is accepted in transcription multipart form
fields; form values take precedence. Repeated options and explicit `false`
values are preserved. Provider-side language/model/account restrictions still
apply; forwarding an option is not proof every model supports it.

`response_format` supports `json` (default), `text`, `verbose_json`, `srt`, and
`vtt`. Subtitle formats request utterances. Multichannel text is joined with
newlines. `verbose_json` includes text, language, duration and words, plus the
complete provider JSON under `deepgram`, retaining enrichment such as speaker
labels, paragraphs, summaries, topics, intents, sentiment and entities. Choose
this format to receive those fields: plain JSON/text/subtitles do not reproduce
all enrichment. Numerically precise enrichment is retained as raw JSON.

## Synthesis options and output

Input must contain 1–2,000 Unicode characters and cannot be whitespace-only.
Native options are `encoding`, `sample_rate`, `container`, `bit_rate`,
`mip_opt_out`, `tag`, and `speed`; the OpenAI `speed` field is also accepted.
Conflicting formats, duplicate scalar options, invalid speed, unsupported codec,
container, sample-rate and bitrate combinations fail before dispatch.

| `response_format` | Upstream encoding/container |
| --- | --- |
| omitted / `mp3` | `mp3` (unless omitted with an explicit native encoding) |
| `aac` / `flac` | matching encoding |
| `opus` | `opus` / `ogg` |
| `wav` | `linear16` / `wav` |
| `pcm` | `linear16` / `none` |

Native `mulaw` and `alaw` are available when `response_format` is omitted.
Raw linear16 defaults to 24 kHz; mulaw/alaw default to 8 kHz. Raw duration uses
the resolved rate and bytes per sample, not an assumed universal sample rate.

## Accounting and failure behavior

The visible gateway model's configured price and billing mode apply. Character
billing counts Unicode input characters; duration billing uses uploaded or
returned media time, not HTTP latency. Audio longer than one hour is not silently
clipped to the video-task duration limit. Estimates reject overflowing quota
conversions before reserving funds; settlement saturates and records an
admin-only quota audit marker instead of wrapping into a credit. Monetary
settlement follows the existing centralized rounding policy.

Successful provider responses are buffered (64 MiB maximum per response) and
validated before any client body is committed or billable usage returned.
Malformed/interrupted responses can therefore take normal channel fallback or
refund the reservation when attempts are exhausted. Upstream 402/429 do not
terminate ordinary eligible fallback. No cross-request upstream-429 cooldown
is created by this adapter. This is not a guarantee that a later provider will
accept the request.

WAV validation checks available bytes, declared sizes and sample alignment;
streaming unknown sizes (`0` / `0xffffffff`) are supported. FLAC frames/CRCs and
sample totals are decoded. Ogg Opus requires complete pages, identification and
end-of-stream; chained/multiplexed Opus is rejected. AAC checks complete ADTS
frames. These checks are **not** universal integrity proofs: AAC/Opus are not
fully decoded, unknown-size WAV cannot detect a sample-aligned truncation, and
this is not an antivirus or general media-validation service.

## Not implemented

WebSocket live transcription/TTS, Voice Agent, Flux conversational APIs,
`/v2/speak`, Read/text intelligence as a standalone endpoint, URL-based audio
ingestion, callbacks/asynchronous jobs, OpenAI audio translations, speech
`instructions` and `stream_format` are not implemented by this synchronous
adapter. Callback parameters are rejected rather than accepting an untracked
billable asynchronous job. Unknown query options are not forwarded. REST TTS
is buffered, not a low-latency streaming transport; `stream_options` does not
apply.

## Verification boundary

Local tests use loopback HTTP providers, SQLite accounting and original silent
media fixtures; no paid/live Deepgram account was used. They cover raw dispatch,
headers/options, text/enrichment/subtitles, successful and malformed media,
wallet/package/API-key deductions, failure refunds, same-model 402/429 fallback,
long audio, and quota overflow. Live voice/language/model entitlement and all
provider-specific option combinations remain deployment acceptance work.

Official references consulted:

- <https://developers.deepgram.com/reference/speech-to-text/listen-pre-recorded>
- <https://developers.deepgram.com/reference/text-to-speech/speak-request>
- <https://developers.deepgram.com/docs/tts-media-output-settings>
