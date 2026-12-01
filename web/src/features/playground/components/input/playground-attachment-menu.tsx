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
import {
  CameraIcon,
  FileIcon,
  ImageIcon,
  Loader2Icon,
  MonitorUpIcon,
  PaperclipIcon,
} from 'lucide-react'
import { nanoid } from 'nanoid'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  PromptInputButton,
  usePromptInputAttachments,
} from '@/components/ai-elements/prompt-input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

import { uploadPlaygroundFile } from '../../api'
import {
  capturePageSnapshotFile,
  captureScreenshotFile,
  isCameraCaptureSupported,
  isImageFile,
  isScreenCaptureSupported,
  isTextLikeFile,
  readTextFile,
} from '../../lib'
import type {
  MessageAttachment,
  UploadedDocumentAttachment,
} from '../../types'
import { PlaygroundCameraDialog } from './playground-camera-dialog'

type PlaygroundAttachmentMenuProps = {
  disabled?: boolean
  chatUUID?: string
  /** Adds parsed document/binary files as removable attachment chips above the textarea. */
  onAddDocuments: (docs: UploadedDocumentAttachment[]) => void
  /** Adds images extracted from inside uploaded documents (DOCX/PDF/PPTX/XLSX). */
  onAddExtractedImages?: (images: MessageAttachment[]) => void
  /** Notifies parent while uploads are in flight so submit/Enter is locked. */
  onUploadingChange?: (uploading: boolean) => void
}

export function PlaygroundAttachmentMenu(props: PlaygroundAttachmentMenuProps) {
  const { t } = useTranslation()
  const attachments = usePromptInputAttachments()
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const [cameraOpen, setCameraOpen] = useState(false)
  const [uploading, setUploading] = useState(false)

  const setUploadingState = (next: boolean) => {
    setUploading(next)
    props.onUploadingChange?.(next)
  }

  const handleScreenshot = async () => {
    try {
      const file = isScreenCaptureSupported()
        ? await captureScreenshotFile()
        : await capturePageSnapshotFile()
      attachments.add([file])
    } catch (error) {
      if (error instanceof DOMException && error.name === 'NotAllowedError') {
        return
      }
      toast.error(t('Could not take the screenshot, please try again'))
    }
  }

  const handleCamera = () => {
    if (!isCameraCaptureSupported()) {
      toast.error(t('Camera is not supported in this browser'))
      return
    }
    setCameraOpen(true)
  }

  const handleFilesSelected = async (fileList: FileList | null) => {
    if (!fileList?.length) return

    const files = [...fileList]
    const images = files.filter((file) => isImageFile(file))
    if (images.length > 0) {
      attachments.add(images)
    }

    const docs = files.filter((file) => !isImageFile(file))
    if (docs.length === 0) return

    setUploadingState(true)
    try {
      for (const file of docs) {
        try {
          const uploaded = await uploadPlaygroundFile(
            file,
            props.chatUUID || 'default'
          )
          const embeddedImages = uploaded.images ?? []
          props.onAddDocuments([
            {
              id: nanoid(),
              filename: uploaded.filename,
              size: uploaded.size,
              kind: uploaded.kind,
              workspace_path: uploaded.workspace_path,
              extracted_text: uploaded.extracted_text,
              truncated: uploaded.truncated,
              image_count: embeddedImages.length,
            },
          ])
          // PDF pages are embedded JPEGs, so attaching every extracted image
          // turned a single PDF upload into a wall of full-page images next to
          // the file chip. The extracted text and the document card are enough;
          // the images stay available in the workspace for tools that need
          // them. Other office documents still expose their embedded images.
          if (
            uploaded.kind !== 'pdf' &&
            embeddedImages.length > 0 &&
            props.onAddExtractedImages
          ) {
            props.onAddExtractedImages(
              embeddedImages.map((img) => ({
                url: img.data_url,
                mediaType: img.mime_type,
                filename: `${uploaded.filename} / ${img.filename}`,
              }))
            )
          }
          toast.success(
            t('Uploaded and parsed {{filename}}', {
              filename: uploaded.filename,
            })
          )
        } catch (err) {
          // Graceful client-side fallback for plain text files if server upload is unavailable
          if (isTextLikeFile(file)) {
            const content = await readTextFile(file)
            props.onAddDocuments([
              {
                id: nanoid(),
                filename: file.name,
                size: file.size,
                kind: 'text',
                workspace_path: file.name,
                extracted_text: content,
              },
            ])
          } else {
            toast.error(
              err instanceof Error
                ? err.message
                : t('Failed to process file {{filename}}', {
                    filename: file.name,
                  })
            )
          }
        }
      }
    } finally {
      setUploadingState(false)
    }
  }

  return (
    <>
      <input
        aria-label={t('Upload file')}
        className='hidden'
        multiple
        onChange={(event) => {
          void handleFilesSelected(event.target.files)
          event.target.value = ''
        }}
        ref={fileInputRef}
        type='file'
      />

      <DropdownMenu modal={false}>
        <Tooltip>
          <TooltipTrigger
            render={
              <DropdownMenuTrigger
                render={
                  <PromptInputButton
                    aria-label={t('Add attachment')}
                    className='text-muted-foreground hover:text-foreground hover:bg-muted/70 shrink-0 font-medium'
                    disabled={props.disabled || uploading}
                    variant='ghost'
                  />
                }
              >
                {uploading ? (
                  <Loader2Icon size={16} className='animate-spin' />
                ) : (
                  <PaperclipIcon size={16} />
                )}
              </DropdownMenuTrigger>
            }
          />
          <TooltipContent>
            <p>{t('Add attachment')}</p>
          </TooltipContent>
        </Tooltip>
        <DropdownMenuContent align='start' side='top'>
          <DropdownMenuItem onClick={() => attachments.openFileDialog()}>
            <ImageIcon className='size-4' />
            {t('Upload photo')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => fileInputRef.current?.click()}>
            <FileIcon className='size-4' />
            {t('Upload document / file')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => void handleScreenshot()}>
            <MonitorUpIcon className='size-4' />
            {t('Take screenshot')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={handleCamera}>
            <CameraIcon className='size-4' />
            {t('Take photo')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <PlaygroundCameraDialog
        onCapture={(file) => attachments.add([file])}
        onOpenChange={setCameraOpen}
        open={cameraOpen}
      />
    </>
  )
}
