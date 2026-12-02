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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  PromptInput,
  PromptInputFooter,
  PromptInputTextarea,
  type PromptInputMessage,
} from '@/components/ai-elements/prompt-input'

import {
  ATTACHMENT_ACCEPT,
  MAX_ATTACHMENTS,
  MAX_ATTACHMENT_SIZE_BYTES,
} from '../../constants'
import {
  countUnsupportedFiles,
  getSubmittableInputText,
  toImageAttachments,
} from '../../lib'
import type {
  AlwaysOnToolId,
  MessageAttachment,
  ModelOption,
  GroupOption,
  ParameterEnabled,
  PlaygroundConfig,
  PlaygroundToolsEnabled,
  ThinkingLevel,
  UploadedDocumentAttachment,
} from '../../types'
import { PlaygroundInputAttachments } from './playground-input-attachments'
import { PlaygroundInputControls } from './playground-input-controls'
import { PlaygroundInputTools } from './playground-input-tools'

interface PlaygroundInputProps {
  config: PlaygroundConfig
  chatUUID?: string
  onSubmit: (payload: {
    text: string
    attachments?: MessageAttachment[]
    documents?: UploadedDocumentAttachment[]
  }) => void
  onStop?: () => void
  disabled?: boolean
  hasMessages?: boolean
  isGenerating?: boolean
  models: ModelOption[]
  modelValue: string
  onModelChange: (value: string) => void
  isModelLoading?: boolean
  groups: GroupOption[]
  groupValue: string
  onGroupChange: (value: string) => void
  onConfigChange: <K extends keyof PlaygroundConfig>(
    key: K,
    value: PlaygroundConfig[K]
  ) => void
  onNewChat?: () => void
  onParameterEnabledChange: (
    key: keyof ParameterEnabled,
    value: boolean
  ) => void
  parameterEnabled: ParameterEnabled
  toolsAvailable: Record<AlwaysOnToolId, boolean>
  toolsEnabled: PlaygroundToolsEnabled
  onToggleTool: (tool: AlwaysOnToolId, enabled: boolean) => void
  thinkingEnabled: boolean
  thinkingLevel: ThinkingLevel
  onThinkingChange: (
    patch: Partial<{ enabled: boolean; level: ThinkingLevel }>
  ) => void
}

export function PlaygroundInput(props: PlaygroundInputProps) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const [pendingDocs, setPendingDocs] = useState<UploadedDocumentAttachment[]>(
    []
  )
  const [extractedImages, setExtractedImages] = useState<MessageAttachment[]>(
    []
  )
  const [isUploading, setIsUploading] = useState(false)

  const handleAddDocuments = (docs: UploadedDocumentAttachment[]) => {
    setPendingDocs((prev) => [...prev, ...docs])
  }

  const handleRemoveDocument = (id: string) => {
    setPendingDocs((prev) => prev.filter((doc) => doc.id !== id))
  }

  const handleAddExtractedImages = (images: MessageAttachment[]) => {
    setExtractedImages((prev) => [...prev, ...images])
  }

  const handleSubmit = (message: PromptInputMessage) => {
    if (isUploading) {
      toast.info(t('Please wait until file upload completes'))
      return
    }
    const effectiveDisabled = Boolean(props.disabled || isUploading)
    const rawText = message.text ?? text
    const submittableText =
      pendingDocs.length > 0 && !effectiveDisabled
        ? rawText
        : getSubmittableInputText(message, effectiveDisabled)

    if (submittableText === null) return

    const unsupportedCount = countUnsupportedFiles(message.files)
    if (unsupportedCount > 0) {
      toast.error(t('Use the paperclip menu to upload non-image documents'))
    }

    const attachments = [
      ...toImageAttachments(message.files),
      ...extractedImages,
    ]
    if (
      !submittableText.trim() &&
      attachments.length === 0 &&
      pendingDocs.length === 0
    ) {
      return
    }

    props.onSubmit({
      text: submittableText,
      attachments: attachments.length > 0 ? attachments : undefined,
      documents: pendingDocs.length > 0 ? pendingDocs : undefined,
    })
    setText('')
    setPendingDocs([])
    setExtractedImages([])
  }

  return (
    <div className='grid w-full min-w-0 shrink-0 gap-3 overflow-x-clip px-2 pb-2 sm:px-3 md:pb-4'>
      <PromptInput
        accept={ATTACHMENT_ACCEPT}
        className='relative'
        groupClassName='bg-card border-border/80 shadow-xl ring-1 ring-border/25 rounded-2xl overflow-hidden transition-all duration-200 focus-within:border-primary/50 focus-within:ring-primary/20'
        maxFileSize={MAX_ATTACHMENT_SIZE_BYTES}
        maxFiles={MAX_ATTACHMENTS}
        onError={(error) => toast.error(error.message)}
        onSubmit={handleSubmit}
      >
        <PlaygroundInputAttachments
          documents={pendingDocs}
          isUploading={isUploading}
          onRemoveDocument={handleRemoveDocument}
        />

        <PromptInputTextarea
          autoComplete='off'
          autoCorrect='off'
          autoCapitalize='off'
          spellCheck={false}
          className='bg-card text-foreground placeholder:text-muted-foreground/80 min-h-24 px-3.5 pt-3.5 pb-3 text-base leading-6 sm:min-h-20 sm:px-5 sm:pt-4 sm:pb-3 sm:leading-7 md:min-h-24'
          disabled={props.disabled}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={(event) => {
            if (isUploading && event.key === 'Enter' && !event.shiftKey) {
              event.preventDefault()
            }
          }}
          placeholder={t('Ask anything')}
          value={text}
        />

        <PromptInputFooter className='border-border/60 bg-card min-w-0 flex-nowrap border-t px-2 py-2 sm:flex-wrap sm:px-3 sm:py-2.5'>
          <PlaygroundInputControls
            disabled={props.disabled}
            groups={props.groups}
            groupValue={props.groupValue}
            hasPendingDocs={pendingDocs.length > 0}
            isGenerating={props.isGenerating}
            isModelLoading={props.isModelLoading}
            isUploading={isUploading}
            models={props.models}
            modelValue={props.modelValue}
            onGroupChange={props.onGroupChange}
            onModelChange={props.onModelChange}
            onStop={props.onStop}
            text={text}
            tools={
              <PlaygroundInputTools
                chatUUID={props.chatUUID}
                config={props.config}
                disabled={props.disabled}
                hasMessages={props.hasMessages}
                onAddDocuments={handleAddDocuments}
                onAddExtractedImages={handleAddExtractedImages}
                onConfigChange={props.onConfigChange}
                onNewChat={props.onNewChat}
                onParameterEnabledChange={props.onParameterEnabledChange}
                onUploadingChange={setIsUploading}
                parameterEnabled={props.parameterEnabled}
                toolsAvailable={props.toolsAvailable}
                toolsEnabled={props.toolsEnabled}
                onToggleTool={props.onToggleTool}
                thinkingEnabled={props.thinkingEnabled}
                thinkingLevel={props.thinkingLevel}
                onThinkingChange={props.onThinkingChange}
              />
            }
          />
        </PromptInputFooter>
      </PromptInput>
    </div>
  )
}
