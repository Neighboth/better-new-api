import { useTranslation } from 'react-i18next'

export function LogPayloadNotices(props: {
  notices?: string[]
  captureVersion?: number
  truncated?: boolean
}) {
  const { t } = useTranslation()
  const labels: Record<string, string> = {
    request_size_limit: t(
      'The request exceeded the capture limit. Some supplied content was not retained.'
    ),
    request_text_limit: t(
      'The request exceeded the capture limit. Some supplied content was not retained.'
    ),
    response_size_limit: t(
      'The response exceeded the capture limit. Some output was not retained.'
    ),
    response_capture_failed: t('Some response content could not be captured.'),
    content_redacted: t(
      'Credentials or private gateway instructions were redacted.'
    ),
    request_capture_failed: t('Some request content could not be captured.'),
    request_not_json: t('Some request content could not be captured.'),
    multipart_capture_failed: t('Some request content could not be captured.'),
    multipart_part_limit: t('Some request content could not be captured.'),
    multipart_field_limit: t('Some request content could not be captured.'),
    media_count_limit: t(
      'Some media exceeded capture limits and was not retained.'
    ),
    media_size_limit: t(
      'Some media exceeded capture limits and was not retained.'
    ),
    media_storage_failed: t('Media was not retained or has expired.'),
    media_unavailable: t('Media was not retained or has expired.'),
    media_type_not_supported: t(
      'Unsupported or unsafe media was not retained.'
    ),
  }
  const messages = new Set(
    (props.notices ?? []).map(
      (code) => labels[code] ?? t('Some supplied content was not retained.')
    )
  )
  if ((props.captureVersion ?? 0) < 2) {
    messages.add(
      t(
        'Historical capture may be incomplete. Missing history or live media cannot be reconstructed.'
      )
    )
  }
  if (props.truncated) {
    messages.add(t('Some supplied content was not retained.'))
  }
  if (messages.size === 0) return null
  return (
    <div
      role='note'
      className='bg-muted/40 text-muted-foreground space-y-1 rounded-lg border px-3 py-2 text-xs'
    >
      {[...messages].map((message) => (
        <p key={message}>{message}</p>
      ))}
    </div>
  )
}
