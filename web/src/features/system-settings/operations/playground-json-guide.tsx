import { BookOpen, Copy } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'

const JSON_SETTINGS_EXAMPLE = `{
  "image_enabled": true,
  "image_models": [
    {
      "model": "image-model-id",
      "display_name": "Shown name (optional)",
      "tag": "Fast",
      "sizes": ["1024x1024", "1024x1792"],
      "qualities": ["standard", "hd"],
      "default_size": "1024x1024",
      "default_quality": "standard",
      "reference_image": true,
      "max_reference_images": 5,
      "max_total_references": 6,
      "max_prompt_length": 12000,
      "reference_image_weight": 1,
      "reference_file_limits": {
        "image_max_mib": 8,
        "allowed_formats": ["png", "jpg", "webp"],
        "format_max_mib": { "png": 12 }
      },
      "constraints": [
        {
          "qualities": ["hd"],
          "max_reference_images": 2,
          "max_prompt_length": 8000,
          "min_image_references": 1
        }
      ]
    }
  ],
  "video_enabled": true,
  "video_models": [
    {
      "model": "video-model-id",
      "display_name": "Video model",
      "durations": [5, 10],
      "ratios": ["16:9", "9:16"],
      "qualities": ["standard", "high"],
      "default_duration": 5,
      "default_ratio": "16:9",
      "default_quality": "standard",
      "edit_mode": "supported",
      "audio": true,
      "audio_reference": true,
      "max_audio_references": 2,
      "video_reference": true,
      "max_video_references": 1,
      "max_total_references": 8,
      "reference_audio_weight": 2,
      "reference_video_weight": 3,
      "reference_file_limits": {
        "video_max_mib": 32,
        "audio_max_mib": 16,
        "allowed_formats": ["mp4", "webm", "wav", "mp3"]
      }
    }
  ],
  "studio_enabled": true,
  "studio_default_model": "video-model-id",
  "playground_default_model": "text-model-id",
  "playground_hidden_models": ["legacy-model-id"],
  "studio_discord_gate_models": "members-chat, studio-image",
  "prompt_optimizer_model": "text-model-id",
  "prompt_optimizer_system_prompt": "Rewrite the prompt into safe, detailed English. Output only the final prompt text.",
  "code_execution_enabled": true,
  "code_exec_per_container_ram_mb": 256,
  "code_exec_per_container_storage_mb": 128,
  "code_exec_per_container_cpu_percent": 50,
  "code_exec_timeout_value": 30,
  "code_exec_timeout_unit": "seconds",
  "code_exec_upload_bandwidth_value": 8,
  "code_exec_upload_bandwidth_unit": "Mbps",
  "code_exec_global_max_ram_mb": 2048,
  "playground_downloads_max_global_gb": 10,
  "playground_downloads_retention_hours": 72
}`

type GuideSectionProps = {
  title: string
  children: React.ReactNode
}

function GuideSection(props: GuideSectionProps) {
  return (
    <section className='space-y-1.5'>
      <h4 className='text-foreground font-medium'>{props.title}</h4>
      <div className='text-muted-foreground space-y-1 text-xs leading-5'>
        {props.children}
      </div>
    </section>
  )
}

export function PlaygroundJsonGuide() {
  const { t } = useTranslation()

  const copyExample = async () => {
    try {
      await navigator.clipboard.writeText(JSON_SETTINGS_EXAMPLE)
      toast.success(t('JSON example copied'))
    } catch {
      toast.error(t('Could not copy the JSON example'))
    }
  }

  return (
    <details className='bg-muted/20 rounded-xl border p-4'>
      <summary className='flex cursor-pointer list-none items-center gap-2 text-sm font-semibold [&::-webkit-details-marker]:hidden'>
        <BookOpen aria-hidden='true' className='text-primary size-4' />
        {t('JSON mode usage guide')}
      </summary>
      <div className='mt-4 space-y-4'>
        <p className='text-muted-foreground text-xs leading-5'>
          {t(
            'Use JSON mode when you need to review or transfer a complete Playground and Studio configuration. Unknown fields are ignored; values are still validated by the server before they are saved.'
          )}
        </p>
        <p className='text-muted-foreground text-xs leading-5'>
          {t(
            'This guide documents every field the document accepts: model entries, option arrays, defaults, conditional constraints, reference budgets and file limits, the prompt optimizer, the Discord gate, and every code execution limit with its allowed range.'
          )}
        </p>
        <div className='grid gap-4 md:grid-cols-2'>
          <GuideSection title={t('JSON mode workflow')}>
            <p>
              {t(
                'JSON mode edits the complete Playground and Studio configuration as one document. Saving replaces the configuration in a single bulk request; omitted sections keep their current saved values.'
              )}
            </p>
            <p>
              {t(
                'A failed parse or a rejected value keeps the previously saved configuration active. Fix the reported field and save again.'
              )}
            </p>
            <p>
              {t(
                'The copyable example below is a working starting point: copy it, adjust the values and paste it into the editor.'
              )}
            </p>
            <p>
              {t(
                'Opening JSON mode loads the current saved settings into the editor. The draft stays local until you save it; going back to the form view discards the draft.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Top-level document keys')}>
            <p>
              {t(
                'The document accepts image_enabled, image_models, video_enabled, video_models, studio_enabled, studio_default_model, playground_default_model, playground_hidden_models, prompt_optimizer_model, prompt_optimizer_system_prompt and the code_exec_* sandbox limits.'
              )}
            </p>
            <p>
              {t(
                'studio_discord_gate_models, studio_discord_gate_regex, studio_discord_gate_invite_url and studio_discord_gate_guild_id configure the Studio Discord gate. image_model and video_model are legacy single-model aliases; the array forms take precedence.'
              )}
            </p>
            <p>
              {t(
                'Only keys the server knows are saved; unknown keys are ignored without an error. Omitted keys keep their current saved values, so a partial document is a valid edit.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Model entries')}>
            <p>
              {t(
                'Each item in image_models or video_models is independent. model is the upstream ID. display_name is only the administrator-facing label; if it is empty, the ID is shown.'
              )}
            </p>
            <p>
              {t(
                'Keep IDs stable after users have saved history. Use tag for a short label such as Fast or HQ. Options that are not listed are not offered by the Studio selector.'
              )}
            </p>
            <p>
              {t(
                'A model entry with an empty model ID is dropped when saving. The same ID may appear in both arrays only when the two surfaces intentionally share one upstream model.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Media capabilities')}>
            <p>
              {t(
                'Image models use sizes, qualities, ratios, reference_image and max_reference_images. Video models use durations, ratios, qualities, audio, audio_reference and video_reference.'
              )}
            </p>
            <p>
              {t(
                'edit_mode may be none, supported, or only. only requires an input video. Default values must be members of their corresponding option arrays.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Image model options')}>
            <p>
              {t(
                'sizes and ratios restrict the offered dimensions. qualities restricts quality levels. reference_image enables reference uploads and max_reference_images caps their count; 0 disables them.'
              )}
            </p>
            <p>
              {t(
                'Default values must belong to their matching option arrays. max_prompt_length is measured in Unicode characters and applies to the composer, edit dialog and prompt optimizer.'
              )}
            </p>
            <p>
              {t(
                'default_size and default_quality preselect the offered values; a default that is missing from its option array is rejected. image_enabled switches the whole image surface on or off.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Video model options')}>
            <p>
              {t(
                'durations lists allowed clip lengths in seconds. ratios, qualities, audio and audio_reference decide what the video form offers. video_reference enables input videos and max_video_references caps them.'
              )}
            </p>
            <p>
              {t(
                'edit_mode may be none, supported or only. supported shows the edit action when a video exists; only requires an input video for every generation.'
              )}
            </p>
            <p>
              {t(
                'max_audio_references and max_total_references share the budget across image, audio and video references.'
              )}
            </p>
            <p>
              {t(
                'default_ratio must exist in ratios and default_duration must exist in durations. audio marks that the model generates an audio track; it does not by itself allow audio reference uploads.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Reference budget and weights')}>
            <p>
              {t(
                'Every reference consumes shared budget units: reference_image_weight for images, reference_audio_weight for audio and reference_video_weight for video. The default cost is 1 unit and the value is capped at 50.'
              )}
            </p>
            <p>
              {t(
                'max_total_references caps the combined units of one generation. min_image_references, min_audio_references and min_video_references are required minimums; a request that cannot satisfy them is rejected before generation starts.'
              )}
            </p>
            <p>
              {t(
                'The weight and minimum fields may also appear inside a constraints rule; while the rule matches, its values override the model-level fields.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Conditional constraints')}>
            <p>
              {t(
                'constraints are evaluated in order. A rule matches only when every non-empty condition matches. Use durations, qualities, ratios and minimum reference counts as conditions.'
              )}
            </p>
            <p>
              {t(
                'Use durations_only, qualities_only or ratios_only to narrow choices. A positive maximum sets a cap; -1 disables a reference type. Later matching rules override earlier values.'
              )}
            </p>
            <p>
              {t(
                'Condition arrays are matched against the current selection: durations holds clip lengths in seconds, qualities and ratios hold the exact strings the selector offers.'
              )}
            </p>
            <p>
              {t(
                'Set max_reference_images to -1 to disable reference images for a matched rule, or to a positive number to cap them; 0 keeps the model-level value. The same convention applies to max_audio_references, max_video_references and max_total_references.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Prompt and reference limits')}>
            <p>
              {t(
                'max_prompt_length is measured in Unicode characters. It applies to the composer, edit dialog and prompt optimizer. max_total_references is a shared cap; use the type-specific maximums for image, audio and video.'
              )}
            </p>
            <p>
              {t(
                'reference_file_limits accepts image_max_mib, audio_max_mib, video_max_mib and format_max_mib. allowed_formats narrows uploads, frames and fetched URLs. An empty list keeps the supported-format default.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Reference file limits')}>
            <p>
              {t(
                'reference_file_limits accepts image_max_mib, audio_max_mib and video_max_mib as per-type caps and format_max_mib as per-format caps. Values are capped at 256 MiB.'
              )}
            </p>
            <p>
              {t(
                'allowed_formats narrows uploads, start and end frames and fetched URL snapshots to the listed extensions. An empty or missing list keeps the built-in supported-format default.'
              )}
            </p>
            <p>
              {t(
                'Format and size rules are enforced again on the server for every upload, frame and fetched URL, so a modified client cannot bypass them.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Prompt optimizer')}>
            <p>
              {t(
                'prompt_optimizer_model is required when Studio generation is enabled. The optimizer receives the selected model limits and must return a prompt within max_prompt_length.'
              )}
            </p>
            <p>
              {t(
                'The optimizer does not bypass reference format, size, access, moderation or model capability checks. Search-added references consume the same configured reference budget.'
              )}
            </p>
            <p>
              {t(
                'prompt_optimizer_system_prompt is the instruction the optimizer model receives; keep the language and safety requirements you need. The optimizer must return only the final prompt text.'
              )}
            </p>
            <p>
              {t(
                'prompt_optimizer_enabled is forced to true when saving in JSON mode, and thinking blocks are stripped from the optimizer answer before it is used.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Discord gate and model access')}>
            <p>
              {t(
                'studio_discord_gate_models is a comma-separated model ID list. studio_discord_gate_regex is an optional RE2 expression. If either is set, Discord Bot and Discord OAuth prerequisites must be available.'
              )}
            </p>
            <p>
              {t(
                'The gate is an access check, not a replacement for authentication, moderation, quotas or channel availability. Keep invite and guild IDs consistent with the configured Discord server.'
              )}
            </p>
            <p>
              {t(
                'Guild members are matched by membership plus the model list or the regular expression; a request that matches neither is rejected before any generation is submitted.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Playground default and hidden models')}>
            <p>
              {t(
                'playground_default_model preselects the Playground chat model. playground_hidden_models removes the listed model IDs from the Playground selector without touching their prices or channel access.'
              )}
            </p>
            <p>
              {t(
                'Hidden models remain callable through the API; the list only changes what the Playground selector shows.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Sandbox and security')}>
            <p>
              {t(
                'code_execution_enabled controls the Playground tool. The worker uses bubblewrap and Linux OS isolation with a non-root service account, dropped capabilities, bounded workspace and checked egress.'
              )}
            </p>
            <p>
              {t(
                'Resource limits are per container and global: RAM, storage, CPU, timeout and upload/download bandwidth. Do not enable privileged mode, host networking, a Docker socket or a root fallback to make execution work.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Code execution limits')}>
            <p>
              {t(
                'Per-container limits: code_exec_per_container_ram_mb accepts 32 to 65536, code_exec_per_container_storage_mb accepts 16 to 102400, and code_exec_per_container_cpu_percent accepts 5 to 6400.'
              )}
            </p>
            <p>
              {t(
                'Global ceilings: code_exec_global_max_ram_mb accepts 128 to 262144, code_exec_global_max_storage_mb accepts 128 to 1048576, and code_exec_global_max_cpu_percent accepts 10 to 6400. A request that would exceed a ceiling is rejected as sandbox capacity reached instead of waiting in a queue.'
              )}
            </p>
            <p>
              {t(
                'code_exec_timeout_value together with code_exec_timeout_unit (seconds, minutes or hours) bounds one execution. Out-of-range values are rejected by the server before they are stored.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Sandbox bandwidth limits')}>
            <p>
              {t(
                'code_exec_upload_bandwidth_value and code_exec_download_bandwidth_value limit how much data one execution can move in each direction. Their unit fields accept kbps, Mbps, Gbps, kB/s, MB/s, GB/s, KiB/s, MiB/s and GiB/s.'
              )}
            </p>
            <p>
              {t(
                'A value of 0 disables the limit for that direction. The limits are enforced on the relay connection itself, not only in the settings UI.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Downloads storage')}>
            <p>
              {t(
                'playground_downloads_max_global_gb caps the total disk space used by Playground downloads, and playground_downloads_retention_hours sets how long download files are kept before the cleanup worker deletes them.'
              )}
            </p>
            <p>
              {t(
                'When the cap is reached, new downloads are rejected until cleanup frees space. Existing files are deleted only after their retention window has passed.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Search and other settings')}>
            <p>
              {t(
                'The Web Search section and Model Access rules stay authoritative for search engines, prices, surface toggles and per-model access. JSON mode cannot disable moderation or access checks.'
              )}
            </p>
            <p>
              {t(
                'Use the regular settings panels for options that are not shown in the example; JSON mode only stores the document you submit.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Safe editing workflow')}>
            <p>
              {t(
                'Open JSON mode to create a draft, validate it locally, then save. A failed parse or server validation leaves the previous saved configuration unchanged.'
              )}
            </p>
            <p>
              {t(
                'Do not paste provider API keys, OAuth secrets, cookies, signed URLs or database credentials into this document. Settings are stored as site options and are visible to administrators.'
              )}
            </p>
            <p>
              {t(
                'Before a large change, copy the draft out of the editor and keep it as a backup; restoring it is just pasting it back and saving.'
              )}
            </p>
          </GuideSection>
          <GuideSection title={t('Troubleshooting')}>
            <p>
              {t(
                'If saving fails, check the field name in the error, array item order and that every default value is present in its option list.'
              )}
            </p>
            <p>
              {t(
                'Keep a copy of a working configuration before large changes. Models referenced by ID must exist in the site catalog.'
              )}
            </p>
            <p>
              {t(
                'Common rejections: a default value that is not in its option array, a maximum other than 0 or -1 below zero, a misspelled key, or a missing prompt_optimizer_model while Studio generation is enabled.'
              )}
            </p>
            <p>
              {t(
                'The save error names the first rejected field; fix that field first, then save again. The form view and the JSON view edit the same settings, so you can always switch back.'
              )}
            </p>
          </GuideSection>
        </div>
        <div className='space-y-2'>
          <div className='flex items-center justify-between gap-2'>
            <h4 className='text-foreground text-sm font-medium'>
              {t('Copyable JSON example')}
            </h4>
            <Button
              aria-label={t('Copy JSON example')}
              onClick={() => void copyExample()}
              size='sm'
              type='button'
              variant='outline'
            >
              <Copy aria-hidden='true' className='size-3.5' />
              {t('Copy')}
            </Button>
          </div>
          <pre className='bg-background max-h-96 overflow-auto rounded-lg border p-3 text-[11px] leading-5'>
            <code>{JSON_SETTINGS_EXAMPLE}</code>
          </pre>
        </div>
      </div>
    </details>
  )
}
