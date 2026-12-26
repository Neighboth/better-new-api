import { useTranslation } from 'react-i18next'

// Backend size-limit errors carry the limit in parentheses, e.g.
// "Studio reference exceeds the selected model's size limit (2 MiB)". Keep the
// template as a translation key with a {{limit}} placeholder.
const SIZE_LIMIT_ERROR =
  /^Studio reference exceeds the selected model's size limit \(([^)]+)\)$/

// Store error keys in history and translate when displaying them so an
// existing generation follows the current UI language after a refresh.
export function StudioGenerationError(props: { error?: string }) {
  const { t } = useTranslation()
  const error = props.error || 'Generation failed'
  const sizeLimit = error.match(SIZE_LIMIT_ERROR)
  if (sizeLimit) {
    return (
      <>
        {t(
          "Studio reference exceeds the selected model's size limit ({{limit}})",
          { limit: sizeLimit[1] }
        )}
      </>
    )
  }
  return <>{t(error)}</>
}
