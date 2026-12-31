import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { VideoJsPlayer } from '@/features/studio/components/video-js-player'
import { api } from '@/lib/api'

export interface LogPayloadMedia {
  id: string
  direction: 'request' | 'response'
  message_index?: number
  kind: 'image' | 'audio' | 'video' | 'file'
  name: string
  mime?: string
  size?: number
  status: string
}

function RetainedMedia(props: {
  logId: number
  requestId?: string
  asset: LogPayloadMedia
}) {
  const { t } = useTranslation()
  const [load, setLoad] = useState(false)
  const [url, setUrl] = useState('')
  const [previewFailed, setPreviewFailed] = useState(false)
  const asset = props.asset
  const isTaskVideo = asset.id === 'task-video' && asset.kind === 'video'
  const byteLimit = (isTaskVideo ? 128 : 8) * 1024 * 1024
  const media = useQuery({
    queryKey: ['usage-log-media', props.logId, props.requestId, asset.id],
    queryFn: async ({ signal }) => {
      if (asset.size && asset.size > byteLimit) {
        throw new Error('Media unavailable')
      }
      const controller = new AbortController()
      const response = await api.get<Blob>(
        `/api/log/${props.logId}/payload/media/${encodeURIComponent(asset.id)}`,
        {
          params: props.requestId ? { request_id: props.requestId } : undefined,
          responseType: 'blob',
          signal: AbortSignal.any([signal, controller.signal]),
          onDownloadProgress: (progress) => {
            if (
              progress.loaded > byteLimit ||
              (progress.total ?? 0) > byteLimit
            ) {
              controller.abort()
            }
          },
          disableDuplicate: true,
          skipErrorHandler: true,
          timeout: isTaskVideo ? 180_000 : 60_000,
        }
      )
      if (
        signal.aborted ||
        controller.signal.aborted ||
        !(response.data instanceof Blob) ||
        !response.data.size ||
        response.data.size > byteLimit ||
        (isTaskVideo
          ? !['video/mp4', 'video/webm', 'video/quicktime'].includes(
              response.data.type.split(';')[0]
            )
          : response.data.type.split(';')[0] !== asset.mime)
      ) {
        throw new Error('Media unavailable')
      }
      return response.data
    },
    enabled: load && asset.status === 'retained',
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
  })

  useEffect(() => {
    if (!media.data) return
    const objectUrl = URL.createObjectURL(media.data)
    setUrl(objectUrl)
    return () => URL.revokeObjectURL(objectUrl)
  }, [media.data])

  return (
    <div className='bg-card min-w-0 space-y-2 rounded-lg border p-3 text-xs'>
      <div className='font-medium break-all'>{asset.name}</div>
      <div className='text-muted-foreground break-all'>
        {asset.mime} {asset.size ? `· ${asset.size.toLocaleString()} B` : ''}
      </div>
      {asset.status !== 'retained' || media.isError ? (
        <p role='status'>{t('Media was not retained or has expired.')}</p>
      ) : (
        <>
          {!url && (
            <Button
              type='button'
              size='sm'
              variant='outline'
              disabled={media.isFetching}
              onClick={() => setLoad(true)}
            >
              {t('Load media preview')}
            </Button>
          )}
          {media.isFetching && <p role='status'>{t('Loading media...')}</p>}
          {url && (
            <>
              {asset.kind === 'image' && (
                <img
                  src={url}
                  alt={asset.name}
                  onError={() => setPreviewFailed(true)}
                  className='max-h-72 max-w-full object-contain'
                />
              )}
              {asset.kind === 'audio' && (
                <audio
                  src={url}
                  controls
                  preload='metadata'
                  aria-label={asset.name}
                  onError={() => setPreviewFailed(true)}
                  className='w-full'
                />
              )}
              {asset.kind === 'video' && (
                <VideoJsPlayer
                  src={url}
                  direct
                  preload='metadata'
                  onError={() => setPreviewFailed(true)}
                  className='max-h-80 w-full'
                />
              )}
              {previewFailed && (
                <p role='status'>
                  {t(
                    'Media preview could not be played. You can still download the retained file.'
                  )}
                </p>
              )}
              <a
                href={url}
                download={asset.name}
                className='inline-block underline underline-offset-4'
              >
                {t('Download media')}
              </a>
            </>
          )}
        </>
      )}
    </div>
  )
}

export function LogPayloadMediaList(props: {
  logId: number
  requestId?: string
  media?: LogPayloadMedia[]
  direction: 'request' | 'response'
}) {
  const { t } = useTranslation()
  const media =
    props.media?.filter((asset) => asset.direction === props.direction) ?? []
  if (media.length === 0) return null
  return (
    <section
      className='space-y-2'
      aria-label={
        props.direction === 'request' ? t('Input media') : t('Output media')
      }
    >
      <h4 className='text-xs font-semibold'>
        {props.direction === 'request' ? t('Input media') : t('Output media')}
      </h4>
      {media.map((asset) => (
        <RetainedMedia
          key={`${props.logId}:${props.requestId}:${asset.id}`}
          logId={props.logId}
          requestId={props.requestId}
          asset={asset}
        />
      ))}
    </section>
  )
}
