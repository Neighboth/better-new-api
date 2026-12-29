# Deepgram response fixtures

`silence.*` contains 250 ms of generated mono silence, not recorded speech or
music. These files exercise media duration/accounting and truncated-response
rejection without external tools at test time.

Generated locally with FFmpeg from `anullsrc`: MP3 and ADTS AAC at 22050 Hz,
FLAC and PCM WAV at 24000 Hz, Ogg Opus at 48000 Hz. MP3/AAC encoder delay and
Opus pre-skip are permitted by the duration assertions.
