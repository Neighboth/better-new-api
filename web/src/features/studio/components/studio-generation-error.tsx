import { useTranslation } from 'react-i18next'

// Store error keys in history and translate when displaying them so an
// existing generation follows the current UI language after a refresh.
export function StudioGenerationError(props: { error?: string }) {
  const { t } = useTranslation()
  return <>{t(props.error || 'Generation failed')}</>
}
