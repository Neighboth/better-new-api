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
import { FileTextIcon, ImageIcon, Loader2Icon, XIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  PromptInputAttachment,
  PromptInputAttachments,
  PromptInputHeader,
  usePromptInputAttachments,
} from '@/components/ai-elements/prompt-input'

import type { UploadedDocumentAttachment } from '../../types'

function formatFileSize(bytes: number): string {
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${bytes} B`
}

interface PlaygroundInputAttachmentsProps {
  documents?: UploadedDocumentAttachment[]
  isUploading?: boolean
  onRemoveDocument?: (id: string) => void
}

/**
 * Renders pending image attachments, uploaded document/binary chips, and active
 * upload progress cleanly above the textarea without dumping file text into it.
 */
export function PlaygroundInputAttachments({
  documents = [],
  isUploading = false,
  onRemoveDocument,
}: PlaygroundInputAttachmentsProps) {
  const { t } = useTranslation()
  const attachments = usePromptInputAttachments()

  if (attachments.files.length === 0 && documents.length === 0 && !isUploading) {
    return null
  }

  return (
    <PromptInputHeader className='flex-wrap gap-2 px-4 pt-3'>
      {attachments.files.length > 0 && (
        <PromptInputAttachments>
          {(attachment) => <PromptInputAttachment data={attachment} />}
        </PromptInputAttachments>
      )}

      {documents.map((doc) => (
        <div
          key={doc.id}
          className='bg-muted/60 border-border/70 flex max-w-[260px] items-center gap-2 rounded-lg border px-2.5 py-1.5 text-xs'
        >
          <div className='bg-primary/10 text-primary flex size-7 shrink-0 items-center justify-center rounded-md'>
            <FileTextIcon className='size-3.5' />
          </div>
          <div className='min-w-0 flex-1'>
            <div className='text-foreground truncate font-medium'>
              {doc.filename}
            </div>
            <div className='text-muted-foreground flex items-center gap-1.5 text-[10px]'>
              <span className='uppercase'>{doc.kind}</span>
              <span>·</span>
              <span>{formatFileSize(doc.size)}</span>
              {Boolean(doc.image_count && doc.image_count > 0) && (
                <>
                  <span>·</span>
                  <span className='inline-flex items-center gap-0.5'>
                    <ImageIcon className='size-2.5' />
                    {doc.image_count}
                  </span>
                </>
              )}
            </div>
          </div>
          {onRemoveDocument && (
            <button
              type='button'
              onClick={() => onRemoveDocument(doc.id)}
              className='text-muted-foreground hover:text-destructive shrink-0 rounded p-0.5 transition-colors'
              aria-label={t('Remove')}
            >
              <XIcon className='size-3.5' />
            </button>
          )}
        </div>
      ))}

      {isUploading && (
        <div className='bg-muted/60 border-border/70 text-muted-foreground flex items-center gap-2 rounded-lg border px-3 py-1.5 text-xs'>
          <Loader2Icon className='size-3.5 animate-spin' />
          <span>{t('Uploading & parsing file...')}</span>
        </div>
      )}
    </PromptInputHeader>
  )
}
