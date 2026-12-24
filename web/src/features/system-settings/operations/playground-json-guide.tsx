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
      "reference_image": true,
      "max_reference_images": 5,
      "max_prompt_length": 12000,
      "reference_file_limits": {
        "image_max_mib": 8,
        "allowed_formats": ["png", "jpg", "webp"],
        "format_max_mib": { "png": 12 }
      },
      "constraints": [
        {
          "qualities": ["hd"],
          "max_reference_images": 2,
          "max_prompt_length": 8000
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
      "edit_mode": "supported",
      "audio": true,
      "audio_reference": true,
      "max_audio_references": 2,
      "video_reference": true,
      "max_video_references": 1,
      "max_total_references": 8,
      "reference_file_limits": {
        "video_max_mib": 32,
        "audio_max_mib": 16,
        "allowed_formats": ["mp4", "webm", "wav", "mp3"]
      }
    }
  ],
  "prompt_optimizer_enabled": true,
  "prompt_optimizer_model": "text-model-id",
  "code_execution_enabled": true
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
