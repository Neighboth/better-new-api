import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

export type ReasoningSliderLevel = 'off' | 'low' | 'medium' | 'high'

export const REASONING_SLIDER_STOPS: Array<{
  id: ReasoningSliderLevel
  labelKey: string
}> = [
  { id: 'off', labelKey: 'Off' },
  { id: 'low', labelKey: 'Low' },
  { id: 'medium', labelKey: 'Medium' },
  { id: 'high', labelKey: 'High' },
]

export function normalizeReasoningSliderLevel(
  enabled: boolean,
  level?: string | null
): ReasoningSliderLevel {
  if (!enabled) return 'off'
  switch (level) {
    case 'lite':
    case 'minimal':
    case 'low':
      return 'low'
    case 'high':
    case 'ultra':
      return 'high'
    case 'off':
    case 'none':
      return 'off'
    default:
      return 'medium'
  }
}

/**
 * Builds model-aware reasoning/thinking request parameters.
 * When set to 'off', explicitly emits disable flags recognized by DeepSeek
 * (including deepseek-v4.1-flash / v3.2 / r1), Qwen3, GLM, Doubao, Claude,
 * Gemini 2.5/3, and OpenAI reasoning models while never sending unsupported
 * vendor fields to strict non-reasoning endpoints like gpt-4o.
 */
export function buildReasoningRequestParams(
  level: ReasoningSliderLevel,
  modelName?: string
): {
  reasoning_effort?: 'none' | 'low' | 'medium' | 'high'
  enable_thinking?: boolean
  thinking?: { type: 'enabled' | 'disabled' }
  chat_template_kwargs?: { enable_thinking: boolean }
} {
  const m = (modelName || '').toLowerCase()
  const isHybridThinkingVendor =
    /deepseek|qwen3|qwq|glm-[45]|doubao|kimi|minimax|seed-1|hunyuan|ernie|step-|baichuan|yi-|llama|mistral|gemma/i.test(
      m
    )
  const isClaude = /claude/i.test(m)
  const isGeminiThinking = /gemini-2\.5|gemini-3/i.test(m)
  const isOpenAIReasoning = /(^|[-_/.])(o1|o3|o4)([-_.]|$)|gpt-5/i.test(m)

  if (level === 'off') {
    if (isHybridThinkingVendor) {
      return {
        enable_thinking: false,
        thinking: { type: 'disabled' },
        chat_template_kwargs: { enable_thinking: false },
        reasoning_effort: 'none',
      }
    }
    if (isClaude) {
      return {
        thinking: { type: 'disabled' },
      }
    }
    if (isGeminiThinking || /gpt-5/i.test(m)) {
      return {
        reasoning_effort: 'none',
      }
    }
    return {}
  }

  if (isHybridThinkingVendor) {
    return {
      reasoning_effort: level,
      enable_thinking: true,
      thinking: { type: 'enabled' },
      chat_template_kwargs: { enable_thinking: true },
    }
  }
  if (isOpenAIReasoning || isGeminiThinking || isClaude) {
    return {
      reasoning_effort: level,
    }
  }
  return {
    reasoning_effort: level,
  }
}

interface ReasoningEffortSliderProps {
  value: ReasoningSliderLevel
  onChange: (value: ReasoningSliderLevel) => void
  disabled?: boolean
  className?: string
  showHeader?: boolean
}

export function ReasoningEffortSlider({
  value,
  onChange,
  disabled = false,
  className,
  showHeader = true,
}: ReasoningEffortSliderProps) {
  const { t } = useTranslation()
  const activeIndex = Math.max(
    0,
    REASONING_SLIDER_STOPS.findIndex((s) => s.id === value)
  )
  const fillPercent = (activeIndex / (REASONING_SLIDER_STOPS.length - 1)) * 100

  return (
    <div className={cn('space-y-2.5 select-none', className)}>
      {showHeader && (
        <div className='flex items-center justify-between gap-2'>
          <span className='text-xs font-semibold'>{t('Reasoning Effort')}</span>
          <span
            className={cn(
              'rounded-full px-2 py-0.5 text-[11px] font-medium',
              value === 'off'
                ? 'bg-muted text-muted-foreground'
                : 'bg-primary/15 text-primary'
            )}
          >
            {t(REASONING_SLIDER_STOPS[activeIndex]?.labelKey ?? 'Off')}
          </span>
        </div>
      )}

      <div className='relative px-1 pt-1 pb-0.5'>
        {/* Visual rail + active fill + stop dots */}
        <div className='bg-muted relative h-2 w-full rounded-full'>
          <div
            className={cn(
              'h-full rounded-full transition-all duration-150',
              value === 'off' ? 'bg-muted-foreground/30' : 'bg-primary'
            )}
            style={{ width: `${fillPercent}%` }}
          />
          <div className='pointer-events-none absolute inset-0 flex items-center justify-between'>
            {REASONING_SLIDER_STOPS.map((stop, idx) => {
              const reached = idx <= activeIndex
              const isCurrent = idx === activeIndex
              return (
                <span
                  key={stop.id}
                  className={cn(
                    'block rounded-full border-2 transition-all duration-150',
                    isCurrent
                      ? value === 'off'
                        ? 'border-muted-foreground bg-background size-4 shadow-sm'
                        : 'border-primary bg-background size-4 shadow-sm'
                      : reached
                        ? 'border-primary bg-primary size-2.5'
                        : 'border-muted-foreground/35 bg-background size-2.5'
                  )}
                />
              )
            })}
          </div>
        </div>

        {/* Native accessible range overlay for smooth dragging & keyboard arrows */}
        <input
          type='range'
          min={0}
          max={REASONING_SLIDER_STOPS.length - 1}
          step={1}
          value={activeIndex}
          disabled={disabled}
          aria-label={t('Reasoning Effort')}
          onChange={(e) => {
            const idx = Number(e.target.value)
            const stop = REASONING_SLIDER_STOPS[idx]
            if (stop) onChange(stop.id)
          }}
          className='absolute inset-0 h-full w-full cursor-pointer opacity-0 disabled:cursor-not-allowed'
        />
      </div>

      {/* Clickable stop labels */}
      <div className='grid grid-cols-4 gap-1'>
        {REASONING_SLIDER_STOPS.map((stop) => {
          const active = stop.id === value
          return (
            <button
              key={stop.id}
              type='button'
              disabled={disabled}
              onClick={() => onChange(stop.id)}
              className={cn(
                'cursor-pointer rounded-md py-1 text-center text-[11px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50',
                active
                  ? stop.id === 'off'
                    ? 'bg-muted text-foreground font-semibold'
                    : 'bg-primary/12 text-primary font-semibold'
                  : 'text-muted-foreground hover:bg-muted/60 hover:text-foreground'
              )}
            >
              {t(stop.labelKey)}
            </button>
          )
        })}
      </div>
    </div>
  )
}
