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
import { useQuery } from '@tanstack/react-query'
import {
  HistoryIcon,
  LayersIcon,
  MessageSquarePlusIcon,
  Trash2Icon,
} from 'lucide-react'
import { useMemo, useRef, useEffect } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { cn } from '@/lib/utils'

import { getPlaygroundRuntimeConfig } from './api'
import { PlaygroundArtifactsPane } from './components/artifacts/playground-artifacts-pane'
import { PlaygroundChat } from './components/chat/playground-chat'
import { PlaygroundInput } from './components/input/playground-input'
import type { ArtifactToolActions } from './lib'
import {
  EMPTY_PLAYGROUND_RUNTIME_CONFIG,
  type AlwaysOnToolId,
  type PlaygroundToolsEnabled,
} from './types'
import {
  useChatHandler,
  usePlaygroundConversation,
  usePlaygroundOptions,
  usePlaygroundState,
} from './hooks'

export function Playground() {
  const { t } = useTranslation()
  const {
    config,
    parameterEnabled,
    toolsEnabled: userToolsEnabled,
    thinking,
    chatUUID,
    chatList,
    messages,
    artifactWorkspace,
    artifactsOpen,
    setArtifactsOpen,
    isLoadingMessages,
    models,
    groups,
    updateMessages,
    updateArtifacts,
    setModels,
    setGroups,
    updateConfig,
    updateParameterEnabled,
    updateToolsEnabled,
    updateThinking,
    switchChat,
    createNewChat,
    deleteChatPermanently,
    clearMessages,
  } = usePlaygroundState()

  const { data: runtimeConfig } = useQuery({
    queryKey: ['playground-runtime-config'],
    queryFn: ({ signal }) => getPlaygroundRuntimeConfig(signal),
    staleTime: 60_000,
  })
  const runtime = runtimeConfig ?? EMPTY_PLAYGROUND_RUNTIME_CONFIG

  const toolsAvailable = useMemo<Record<AlwaysOnToolId, boolean>>(
    () => ({
      web_search: Boolean(runtime.web_search.playground),
      fetch_webpage: true,
      execute_code: runtime.code_execution?.enabled !== false,
      artifacts: true,
      create_download_file: true,
      generate_image: Boolean(runtime.image.enabled),
      generate_video: Boolean(runtime.video.enabled && runtime.video.model),
    }),
    [runtime]
  )

  const toolsEnabled = useMemo<PlaygroundToolsEnabled>(
    () => ({
      web_search:
        toolsAvailable.web_search && Boolean(userToolsEnabled.web_search),
      fetch_webpage:
        toolsAvailable.fetch_webpage &&
        Boolean(userToolsEnabled.fetch_webpage),
      execute_code:
        toolsAvailable.execute_code && Boolean(userToolsEnabled.execute_code),
      artifacts:
        toolsAvailable.artifacts && Boolean(userToolsEnabled.artifacts),
      create_download_file:
        toolsAvailable.create_download_file &&
        Boolean(userToolsEnabled.create_download_file),
      generate_image:
        toolsAvailable.generate_image &&
        Boolean(userToolsEnabled.generate_image),
      generate_video:
        toolsAvailable.generate_video &&
        Boolean(userToolsEnabled.generate_video),
    }),
    [toolsAvailable, userToolsEnabled]
  )

  const artifactEnvRef = useRef(artifactWorkspace.env)
  artifactEnvRef.current = artifactWorkspace.env

  const artifactActions = useMemo<ArtifactToolActions>(
    () => ({
      createProject: (title, files, env) => {
        updateArtifacts((prev) => ({
          ...prev,
          title: title || prev.title || 'Artifact',
          files,
          env: env ? { ...prev.env, ...env } : prev.env,
        }))
        setArtifactsOpen(true)
      },
      updateFile: (path, content) => {
        updateArtifacts((prev) => ({
          ...prev,
          files: { ...prev.files, [path]: content },
        }))
        setArtifactsOpen(true)
      },
      deleteFile: (path) => {
        updateArtifacts((prev) => {
          const next = { ...prev.files }
          delete next[path]
          return { ...prev, files: next }
        })
      },
      clearAll: () => {
        updateArtifacts((prev) => ({ ...prev, files: {} }))
      },
      setEnv: (key, value, remove) => {
        updateArtifacts((prev) => {
          const next = { ...prev.env }
          if (remove) {
            delete next[key]
          } else {
            next[key] = value
          }
          return { ...prev, env: next }
        })
      },
      getEnv: () => artifactEnvRef.current,
    }),
    [setArtifactsOpen, updateArtifacts]
  )

  const { sendChat, stopGeneration, isGenerating } = useChatHandler({
    config,
    chatUUID,
    parameterEnabled,
    toolsEnabled,
    models,
    thinkingEnabled: thinking.enabled,
    thinkingLevel: thinking.level,
    runtime,
    artifactActions,
    onMessageUpdate: updateMessages,
  })

  const {
    editingMessageKey,
    handleSendMessage,
    handleRegenerateMessage,
    handleEditMessage,
    handleEditOpenChange,
    applyEdit,
    handleDeleteMessage,
  } = usePlaygroundConversation({
    messages,
    updateMessages,
    sendChat,
  })

  const handleDeleteCurrentChat = () => {
    handleEditOpenChange(false)
    stopGeneration()
    clearMessages()
  }

  const handleStartNewChat = () => {
    handleEditOpenChange(false)
    stopGeneration()
    createNewChat()
  }

  // Abort ongoing generation immediately when switching model or group
  const prevModelRef = useRef(config.model)
  useEffect(() => {
    if (prevModelRef.current !== config.model) {
      prevModelRef.current = config.model
      if (isGenerating) {
        stopGeneration()
      }
    }
  }, [config.model, isGenerating, stopGeneration])

  const isBusy = isGenerating

  const { isLoadingModels } = usePlaygroundOptions({
    currentGroup: config.group,
    currentModel: config.model,
    setGroups,
    setModels,
    updateConfig,
  })

  const artifactFileCount = Object.keys(artifactWorkspace.files).length

  return (
    <div className='relative flex size-full min-h-0 flex-col overflow-hidden'>
      {/* Slim cloud-chat & Artifacts toolbar */}
      <div className='border-border/50 bg-background/80 flex h-10 shrink-0 items-center justify-between gap-2 border-b px-3 backdrop-blur-sm'>
        <div className='flex items-center gap-1.5'>
          <Popover>
            <PopoverTrigger
              render={
                <Button
                  type='button'
                  size='sm'
                  variant='ghost'
                  className='h-7 gap-1.5 px-2 text-xs'
                />
              }
            >
              <HistoryIcon className='size-3.5' />
              <span>{t('Chats')}</span>
              {chatList.length > 0 && (
                <span className='bg-muted text-muted-foreground rounded px-1 font-mono text-[10px]'>
                  {chatList.length}
                </span>
              )}
            </PopoverTrigger>
            <PopoverContent align='start' className='w-72 p-2'>
              <div className='mb-1.5 flex items-center justify-between px-1.5'>
                <span className='text-xs font-semibold'>
                  {t('Saved conversations')}
                </span>
                <Button
                  type='button'
                  size='sm'
                  variant='ghost'
                  className='h-6 gap-1 px-1.5 text-[11px]'
                  onClick={handleStartNewChat}
                >
                  <MessageSquarePlusIcon className='size-3' />
                  {t('New')}
                </Button>
              </div>
              {chatList.length === 0 ? (
                <p className='text-muted-foreground py-4 text-center text-xs'>
                  {t('No saved conversations yet')}
                </p>
              ) : (
                <div className='max-h-72 space-y-0.5 overflow-y-auto'>
                  {chatList.map((chat) => (
                    <div
                      key={chat.chat_uuid}
                      className={cn(
                        'group flex items-center gap-1 rounded-md px-2 py-1.5 text-xs transition-colors',
                        chat.chat_uuid === chatUUID
                          ? 'bg-primary/10 text-primary font-medium'
                          : 'hover:bg-muted'
                      )}
                    >
                      <button
                        type='button'
                        onClick={() => {
                          stopGeneration()
                          void switchChat(chat.chat_uuid)
                        }}
                        className='min-w-0 flex-1 cursor-pointer truncate text-left'
                      >
                        {chat.title || t('Untitled chat')}
                      </button>
                      <button
                        type='button'
                        onClick={() => void deleteChatPermanently(chat.chat_uuid)}
                        className='text-muted-foreground hover:text-destructive shrink-0 opacity-0 transition-opacity group-hover:opacity-100'
                        aria-label={t('Delete')}
                      >
                        <Trash2Icon className='size-3.5' />
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </PopoverContent>
          </Popover>

          <Button
            type='button'
            size='sm'
            variant='ghost'
            className='h-7 gap-1.5 px-2 text-xs'
            onClick={handleStartNewChat}
          >
            <MessageSquarePlusIcon className='size-3.5' />
            <span className='hidden sm:inline'>{t('New chat')}</span>
          </Button>
        </div>

        <div className='flex items-center gap-1.5'>
          {artifactFileCount > 0 && (
            <Button
              type='button'
              size='sm'
              variant={artifactsOpen ? 'secondary' : 'outline'}
              className='h-7 gap-1.5 px-2.5 text-xs'
              onClick={() => setArtifactsOpen((v) => !v)}
            >
              <LayersIcon className='size-3.5' />
              <span>{t('Artifacts')}</span>
              <span className='bg-primary/15 text-primary rounded px-1 font-mono text-[10px]'>
                {artifactFileCount}
              </span>
            </Button>
          )}
        </div>
      </div>

      {/* Split-screen body: Chat left, Artifacts live workspace right */}
      <div className='flex min-h-0 flex-1 overflow-hidden'>
        <div
          className={cn(
            'flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden',
            artifactsOpen && 'hidden lg:flex'
          )}
        >
          <div className='flex min-h-0 flex-1 flex-col overflow-hidden'>
            <PlaygroundChat
              messages={messages}
              isLoadingMessages={isLoadingMessages}
              onRegenerateMessage={handleRegenerateMessage}
              onEditMessage={handleEditMessage}
              onDeleteMessage={handleDeleteMessage}
              onSelectPrompt={(prompt) => handleSendMessage({ text: prompt })}
              isGenerating={isBusy}
              editingKey={editingMessageKey}
              onCancelEdit={handleEditOpenChange}
              onSaveEdit={(newContent) => applyEdit(newContent, false)}
              onSaveEditAndSubmit={(newContent) => applyEdit(newContent, true)}
            />
          </div>

          <div className='mx-auto w-full max-w-4xl'>
            <PlaygroundInput
              chatUUID={chatUUID}
              config={config}
              disabled={isBusy}
              hasMessages={messages.length > 0}
              groups={groups}
              groupValue={config.group}
              isGenerating={isBusy}
              isModelLoading={isLoadingModels}
              modelValue={config.model}
              models={models}
              onGroupChange={(value) => updateConfig('group', value)}
              onConfigChange={updateConfig}
              onModelChange={(value) => updateConfig('model', value)}
              onNewChat={handleDeleteCurrentChat}
              onParameterEnabledChange={updateParameterEnabled}
              onStop={stopGeneration}
              onSubmit={handleSendMessage}
              parameterEnabled={parameterEnabled}
              toolsAvailable={toolsAvailable}
              toolsEnabled={toolsEnabled}
              onToggleTool={updateToolsEnabled}
              thinkingEnabled={thinking.enabled}
              thinkingLevel={thinking.level}
              onThinkingChange={updateThinking}
            />
          </div>
        </div>

        {artifactsOpen && (
          <div className='h-full w-full shrink-0 lg:w-[50%]'>
            <PlaygroundArtifactsPane
              workspace={artifactWorkspace}
              chatUUID={chatUUID}
              onUpdateFile={(path, content) =>
                artifactActions.updateFile(path, content)
              }
              onDeleteFile={(path) => artifactActions.deleteFile(path)}
              onUpdateEnv={(nextEnv) =>
                updateArtifacts((prev) => ({ ...prev, env: nextEnv }))
              }
              onClose={() => setArtifactsOpen(false)}
            />
          </div>
        )}
      </div>
    </div>
  )
}
