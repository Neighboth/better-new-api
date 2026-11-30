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
import { nanoid } from 'nanoid'
import { useCallback, useEffect, useRef, useState } from 'react'

import {
  deletePlaygroundChat,
  getPlaygroundChat,
  listPlaygroundChats,
  savePlaygroundChat,
  type PlaygroundChatSummary,
} from '../api'
import type { ArtifactWorkspaceState } from '../components/artifacts/playground-artifacts-pane'
import {
  DEFAULT_CONFIG,
  DEFAULT_PARAMETER_ENABLED,
  DEFAULT_THINKING_ENABLED,
  DEFAULT_THINKING_LEVEL,
  DEFAULT_TOOLS_ENABLED,
} from '../constants'
import {
  saveConfig,
  saveParameterEnabled,
  saveToolsEnabled,
  saveThinkingSettings,
  saveMessages,
  applyMessageStateUpdate,
  getInitialParameterEnabled,
  getInitialPlaygroundConfig,
  getInitialToolsEnabled,
  loadMessages,
  loadThinkingSettings,
  type MessageStateUpdater,
} from '../lib'
import type {
  AlwaysOnToolId,
  Message,
  PlaygroundConfig,
  ParameterEnabled,
  PlaygroundToolsEnabled,
  ModelOption,
  GroupOption,
  ThinkingLevel,
} from '../types'

const MESSAGE_SAVE_DEBOUNCE_MS = 600

const EMPTY_ARTIFACT_WORKSPACE: ArtifactWorkspaceState = {
  title: '',
  files: {},
  env: {},
  shareId: undefined,
}

function deriveChatTitle(messages: Message[]): string {
  const firstUser = messages.find((m) => m.from === 'user')
  const raw = firstUser?.versions?.[0]?.content?.trim() ?? ''
  if (!raw) return 'New chat'
  const firstLine = raw.split('\n')[0]?.trim() || raw
  return firstLine.length > 72 ? `${firstLine.slice(0, 72)}...` : firstLine
}

/**
 * Main state management hook for playground with account-synced cloud
 * conversations, artifacts workspace, and environment variables.
 */
export function usePlaygroundState() {
  const [config, setConfig] = useState<PlaygroundConfig>(
    getInitialPlaygroundConfig
  )
  const [parameterEnabled, setParameterEnabled] = useState<ParameterEnabled>(
    getInitialParameterEnabled
  )
  const [toolsEnabled, setToolsEnabled] = useState<PlaygroundToolsEnabled>(
    () => ({
      ...DEFAULT_TOOLS_ENABLED,
      ...getInitialToolsEnabled(),
    })
  )
  const [thinking, setThinking] = useState<{
    enabled: boolean
    level: ThinkingLevel
  }>(() => {
    const saved = loadThinkingSettings()
    return {
      enabled: saved.enabled ?? DEFAULT_THINKING_ENABLED,
      level: saved.level ?? DEFAULT_THINKING_LEVEL,
    }
  })

  const [chatUUID, setChatUUID] = useState<string>(() => nanoid(16))
  const [chatList, setChatList] = useState<PlaygroundChatSummary[]>([])
  const [messages, setMessages] = useState<Message[]>([])
  const [artifactWorkspace, setArtifactWorkspace] =
    useState<ArtifactWorkspaceState>(EMPTY_ARTIFACT_WORKSPACE)
  const [artifactsOpen, setArtifactsOpen] = useState(false)
  const [isLoadingMessages, setIsLoadingMessages] = useState(true)

  const messagesSaveTimerRef = useRef<number | null>(null)
  const latestMessagesRef = useRef<Message[]>(messages)
  const latestArtifactRef = useRef<ArtifactWorkspaceState>(artifactWorkspace)
  const latestChatUUIDRef = useRef<string>(chatUUID)
  const latestModelRef = useRef<string>(config.model)
  const hasLoadedMessagesRef = useRef(false)
  // Chat ids that are currently being deleted. A debounced save that fires
  // while the delete request is in flight must not recreate the record.
  const deletingChatsRef = useRef<Set<string>>(new Set())

  latestArtifactRef.current = artifactWorkspace
  latestChatUUIDRef.current = chatUUID
  latestModelRef.current = config.model

  const [models, setModels] = useState<ModelOption[]>([])
  const [groups, setGroups] = useState<GroupOption[]>([])

  const flushCloudSave = useCallback(async () => {
    const msgs = latestMessagesRef.current
    const art = latestArtifactRef.current
    const currentId = latestChatUUIDRef.current
    // Never persist a conversation whose delete is still in flight; doing so
    // recreates the record and makes the chat reappear after a refresh.
    if (deletingChatsRef.current.has(currentId)) return
    saveMessages(msgs)

    const hasContent =
      msgs.length > 0 || Object.keys(art.files).length > 0
    if (!hasContent) return

    let messagesJson = JSON.stringify(msgs)
    // Safety cap: if inline base64 images bloat messages_json past 10 MB,
    // strip oversized inline data URLs from the cloud snapshot so DB writes never fail.
    if (messagesJson.length > 10 * 1024 * 1024) {
      const compactMsgs = msgs.map((m) => ({
        ...m,
        attachments: m.attachments?.map((att) =>
          att.url.startsWith('data:') && att.url.length > 256 * 1024
            ? { ...att, url: '' }
            : att
        ),
      }))
      messagesJson = JSON.stringify(compactMsgs)
    }

    const saved = await savePlaygroundChat({
      chat_uuid: currentId,
      title: art.title || deriveChatTitle(msgs),
      model: latestModelRef.current,
      messages_json: messagesJson,
      artifact_files_json: JSON.stringify(art.files),
      artifact_env_json: JSON.stringify(art.env),
    })

    if (saved?.share_id && saved.share_id !== art.shareId) {
      setArtifactWorkspace((prev) => {
        const next = { ...prev, shareId: saved.share_id }
        latestArtifactRef.current = next
        return next
      })
    }
    const refreshed = await listPlaygroundChats()
    setChatList(refreshed)
  }, [])

  const schedulePersist = useCallback(
    (delayMs: number = MESSAGE_SAVE_DEBOUNCE_MS) => {
      if (!hasLoadedMessagesRef.current) return
      if (messagesSaveTimerRef.current !== null) {
        window.clearTimeout(messagesSaveTimerRef.current)
      }
      messagesSaveTimerRef.current = window.setTimeout(() => {
        messagesSaveTimerRef.current = null
        void flushCloudSave()
      }, delayMs)
    },
    [flushCloudSave]
  )

  // Load account-synced cloud conversations on mount (falling back to local storage)
  useEffect(() => {
    let cancelled = false
    void (async () => {
      const list = await listPlaygroundChats()
      if (cancelled) return
      setChatList(list)

      if (list.length > 0) {
        const latest = await getPlaygroundChat(list[0].chat_uuid)
        if (cancelled) return
        if (latest) {
          let parsedMsgs: Message[] = []
          let parsedFiles: Record<string, string> = {}
          let parsedEnv: Record<string, string> = {}
          try {
            if (latest.messages_json) parsedMsgs = JSON.parse(latest.messages_json)
          } catch {
            // ignore
          }
          try {
            if (latest.artifact_files_json)
              parsedFiles = JSON.parse(latest.artifact_files_json)
          } catch {
            // ignore
          }
          try {
            if (latest.artifact_env_json)
              parsedEnv = JSON.parse(latest.artifact_env_json)
          } catch {
            // ignore
          }
          setChatUUID(latest.chat_uuid)
          latestChatUUIDRef.current = latest.chat_uuid
          latestMessagesRef.current = parsedMsgs
          setMessages(parsedMsgs)
          setArtifactWorkspace({
            title: latest.title || '',
            files: parsedFiles,
            env: parsedEnv,
            shareId: latest.share_id,
          })
          hasLoadedMessagesRef.current = true
          setIsLoadingMessages(false)
          return
        }
      }

      const localMessages = loadMessages() ?? []
      if (cancelled) return
      latestMessagesRef.current = localMessages
      setMessages(localMessages)
      hasLoadedMessagesRef.current = true
      setIsLoadingMessages(false)
    })()

    return () => {
      cancelled = true
    }
  }, [])

  useEffect(
    () => () => {
      if (messagesSaveTimerRef.current !== null) {
        window.clearTimeout(messagesSaveTimerRef.current)
        void flushCloudSave()
      }
    },
    [flushCloudSave]
  )

  const switchChat = useCallback(async (targetUUID: string) => {
    const rec = await getPlaygroundChat(targetUUID)
    if (!rec) return
    let parsedMsgs: Message[] = []
    let parsedFiles: Record<string, string> = {}
    let parsedEnv: Record<string, string> = {}
    try {
      if (rec.messages_json) parsedMsgs = JSON.parse(rec.messages_json)
    } catch {
      // ignore
    }
    try {
      if (rec.artifact_files_json) parsedFiles = JSON.parse(rec.artifact_files_json)
    } catch {
      // ignore
    }
    try {
      if (rec.artifact_env_json) parsedEnv = JSON.parse(rec.artifact_env_json)
    } catch {
      // ignore
    }
    setChatUUID(rec.chat_uuid)
    latestChatUUIDRef.current = rec.chat_uuid
    latestMessagesRef.current = parsedMsgs
    setMessages(parsedMsgs)
    setArtifactWorkspace({
      title: rec.title || '',
      files: parsedFiles,
      env: parsedEnv,
      shareId: rec.share_id,
    })
    setArtifactsOpen(Object.keys(parsedFiles).length > 0)
  }, [])

  const createNewChat = useCallback(() => {
    const nextId = nanoid(16)
    setChatUUID(nextId)
    latestChatUUIDRef.current = nextId
    latestMessagesRef.current = []
    setMessages([])
    setArtifactWorkspace(EMPTY_ARTIFACT_WORKSPACE)
    setArtifactsOpen(false)
    saveMessages([])
  }, [])

  const deleteChatPermanently = useCallback(
    async (targetUUID?: string) => {
      const idToDelete = targetUUID || latestChatUUIDRef.current
      // Cancel any pending debounced save so it cannot race the delete and
      // recreate the conversation server-side.
      if (messagesSaveTimerRef.current !== null) {
        window.clearTimeout(messagesSaveTimerRef.current)
        messagesSaveTimerRef.current = null
      }
      deletingChatsRef.current.add(idToDelete)
      try {
        await deletePlaygroundChat(idToDelete)
      } finally {
        deletingChatsRef.current.delete(idToDelete)
      }
      const remaining = await listPlaygroundChats()
      setChatList(remaining)
      if (idToDelete === latestChatUUIDRef.current) {
        if (remaining.length > 0) {
          await switchChat(remaining[0].chat_uuid)
        } else {
          createNewChat()
        }
      }
    },
    [createNewChat, switchChat]
  )

  const updateConfig = useCallback(
    <K extends keyof PlaygroundConfig>(key: K, value: PlaygroundConfig[K]) => {
      setConfig((prev) => {
        const updated = { ...prev, [key]: value }
        saveConfig(updated)
        return updated
      })
    },
    []
  )

  const updateParameterEnabled = useCallback(
    (key: keyof ParameterEnabled, value: boolean) => {
      setParameterEnabled((prev) => {
        const updated = { ...prev, [key]: value }
        saveParameterEnabled(updated)
        return updated
      })
    },
    []
  )

  const updateToolsEnabled = useCallback(
    (key: AlwaysOnToolId, value: boolean) => {
      setToolsEnabled((prev) => {
        const updated = { ...prev, [key]: value }
        saveToolsEnabled(updated)
        return updated
      })
    },
    []
  )

  const updateThinking = useCallback(
    (patch: Partial<{ enabled: boolean; level: ThinkingLevel }>) => {
      setThinking((prev) => {
        const updated = { ...prev, ...patch }
        saveThinkingSettings(updated)
        return updated
      })
    },
    []
  )

  const updateMessages = useCallback(
    (updater: MessageStateUpdater) => {
      setMessages((prev) => {
        const newMessages = applyMessageStateUpdate(prev, updater)
        latestMessagesRef.current = newMessages
        schedulePersist()
        return newMessages
      })
    },
    [schedulePersist]
  )

  const updateArtifacts = useCallback(
    (updater: (prev: ArtifactWorkspaceState) => ArtifactWorkspaceState) => {
      setArtifactWorkspace((prev) => {
        const next = updater(prev)
        latestArtifactRef.current = next
        // Persist artifact edits almost immediately so public share URLs always reflect latest code
        schedulePersist(50)
        return next
      })
    },
    [schedulePersist]
  )

  const clearMessages = useCallback(() => {
    void deleteChatPermanently(latestChatUUIDRef.current)
  }, [deleteChatPermanently])

  const resetConfig = useCallback(() => {
    setConfig(DEFAULT_CONFIG)
    setParameterEnabled(DEFAULT_PARAMETER_ENABLED)
    setToolsEnabled(DEFAULT_TOOLS_ENABLED)
    saveConfig(DEFAULT_CONFIG)
    saveParameterEnabled(DEFAULT_PARAMETER_ENABLED)
    saveToolsEnabled(DEFAULT_TOOLS_ENABLED)
  }, [])

  return {
    config,
    parameterEnabled,
    toolsEnabled,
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
    setModels,
    setGroups,
    updateConfig,
    updateParameterEnabled,
    updateToolsEnabled,
    updateThinking,
    updateMessages,
    updateArtifacts,
    switchChat,
    createNewChat,
    deleteChatPermanently,
    clearMessages,
    resetConfig,
  }
}
