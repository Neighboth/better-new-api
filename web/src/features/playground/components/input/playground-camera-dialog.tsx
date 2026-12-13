/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { CameraIcon, Loader2, RefreshCw } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { VideoJsPlayer } from '@/features/studio/components/video-js-player'

import { captureStreamFrame, stopMediaStream } from '../../lib'

type PlaygroundCameraDialogProps = {
  onCapture: (file: File) => void
  onOpenChange: (open: boolean) => void
  open: boolean
}

interface CameraDeviceOption {
  deviceId: string
  label: string
}

/**
 * Live camera preview with multi-camera selection that turns the current frame
 * into an image attachment.
 */
export function PlaygroundCameraDialog(props: PlaygroundCameraDialogProps) {
  const { t } = useTranslation()
  const videoRef = useRef<HTMLVideoElement | null>(null)
  const streamRef = useRef<MediaStream | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [ready, setReady] = useState(false)
  const [capturing, setCapturing] = useState(false)
  const [cameras, setCameras] = useState<CameraDeviceOption[]>([])
  const [selectedDeviceId, setSelectedDeviceId] = useState<string>('')

  const releaseStream = useCallback(() => {
    stopMediaStream(streamRef.current)
    streamRef.current = null
    if (videoRef.current) {
      videoRef.current.srcObject = null
    }
    setReady(false)
  }, [])

  const refreshCameraList = useCallback(
    async (activeTrackDeviceId?: string) => {
      try {
        if (!navigator.mediaDevices?.enumerateDevices) return
        const devices = await navigator.mediaDevices.enumerateDevices()
        const videoInputs = devices
          .filter((d) => d.kind === 'videoinput')
          .map((d, idx) => ({
            deviceId: d.deviceId,
            label: d.label?.trim() || `${t('Camera')} ${idx + 1}`,
          }))
        setCameras(videoInputs)
        if (activeTrackDeviceId) {
          setSelectedDeviceId((prev) => prev || activeTrackDeviceId)
        } else if (videoInputs.length > 0) {
          setSelectedDeviceId((prev) =>
            prev && videoInputs.some((c) => c.deviceId === prev)
              ? prev
              : videoInputs[0].deviceId
          )
        }
      } catch {
        // ignore enumeration errors
      }
    },
    [t]
  )

  useEffect(() => {
    if (!props.open) {
      releaseStream()
      return
    }

    let cancelled = false
    setError(null)
    releaseStream()

    const constraints: MediaStreamConstraints = {
      video: selectedDeviceId
        ? { deviceId: { exact: selectedDeviceId } }
        : true,
    }

    navigator.mediaDevices
      .getUserMedia(constraints)
      .then((stream) => {
        if (cancelled) {
          stopMediaStream(stream)
          return
        }
        streamRef.current = stream
        if (videoRef.current) {
          videoRef.current.srcObject = stream
        }
        setReady(true)
        const trackDeviceId = stream
          .getVideoTracks()[0]
          ?.getSettings?.().deviceId
        void refreshCameraList(trackDeviceId)
      })
      .catch(() => {
        if (!cancelled) {
          setError(t('Camera access was denied or is unavailable'))
        }
      })

    return () => {
      cancelled = true
      releaseStream()
    }
  }, [props.open, selectedDeviceId, releaseStream, refreshCameraList, t])

  const handleCapture = async () => {
    const stream = streamRef.current
    if (!stream) return

    setCapturing(true)
    try {
      const file = await captureStreamFrame(stream, 'camera')
      props.onCapture(file)
      props.onOpenChange(false)
    } catch {
      setError(t('Could not capture the photo, please try again'))
    } finally {
      setCapturing(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='flex flex-col overflow-y-auto sm:max-w-lg'>
        <DialogHeader className='shrink-0'>
          <DialogTitle>{t('Take photo')}</DialogTitle>
          <DialogDescription>
            {t('Capture a photo with your camera and attach it to the message')}
          </DialogDescription>
        </DialogHeader>

        {cameras.length > 1 && (
          <div className='flex items-center gap-2'>
            <Select
              value={selectedDeviceId}
              onValueChange={(val) => {
                if (val) setSelectedDeviceId(val)
              }}
            >
              <SelectTrigger className='h-8 flex-1 text-xs'>
                <SelectValue placeholder={t('Select camera')} />
              </SelectTrigger>
              <SelectContent>
                {cameras.map((cam) => (
                  <SelectItem key={cam.deviceId} value={cam.deviceId}>
                    {cam.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button
              type='button'
              variant='outline'
              size='icon'
              className='size-8 shrink-0'
              onClick={() => void refreshCameraList()}
              aria-label={t('Refresh cameras')}
            >
              <RefreshCw className='size-3.5' />
            </Button>
          </div>
        )}

        {error ? (
          <p className='text-destructive text-sm'>{error}</p>
        ) : (
          <div className='bg-muted relative flex min-h-16 flex-col items-center overflow-hidden rounded-lg'>
            <VideoJsPlayer
              autoPlay
              className='max-h-[50dvh] min-h-0'
              controls={false}
              ref={videoRef}
            />
            {!ready && (
              <div className='absolute inset-0 flex min-h-48 items-center justify-center'>
                <Loader2 className='text-muted-foreground size-5 animate-spin' />
              </div>
            )}
          </div>
        )}

        <DialogFooter className='shrink-0'>
          <Button
            onClick={() => props.onOpenChange(false)}
            type='button'
            variant='outline'
          >
            {t('Cancel')}
          </Button>
          <Button
            disabled={!ready || capturing || Boolean(error)}
            onClick={handleCapture}
            type='button'
          >
            <CameraIcon className='size-4' />
            {t('Capture')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
