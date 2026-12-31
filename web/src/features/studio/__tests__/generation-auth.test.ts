import {
  AxiosError,
  AxiosHeaders,
  type InternalAxiosRequestConfig,
} from 'axios'
import { afterEach, beforeEach, expect, it } from 'vitest'

import { api } from '@/lib/http-client'
import { useAuthStore, type AuthBundle } from '@/stores/auth-store'

import { generateVideo } from '../api'
import type { StudioItem } from '../types'

const originalAdapter = api.defaults.adapter
const bundle: AuthBundle = {
  access_token: 'dashboard-session-fixture',
  token_type: 'Bearer',
  access_expires_at: Math.floor(Date.now() / 1000) + 3600,
  user: { id: 945, username: 'studio-owner', role: 1 },
  session: {
    sid: 'studio-session',
    current: true,
    login_method: 'password',
    ip: '127.0.0.1',
    user_agent: 'fixture',
    created_at: 1000,
    last_active_at: 1000,
    expires_at: Math.floor(Date.now() / 1000) + 86400,
  },
}

beforeEach(() => {
  localStorage.clear()
  useAuthStore.getState().auth.reset()
  useAuthStore.getState().auth.setBundle(bundle)
})

afterEach(() => {
  api.defaults.adapter = originalAdapter
  useAuthStore.getState().auth.reset()
  localStorage.clear()
})

it('submits video through the dashboard route with the current session and public task identity', async () => {
  const requests: InternalAxiosRequestConfig[] = []
  const controller = new AbortController()
  const payload = { model: 'seedance-2.0-fast', prompt: 'blue' }
  api.defaults.adapter = async (config) => {
    requests.push(config)
    return {
      config,
      status: 200,
      statusText: 'OK',
      headers: new AxiosHeaders({ 'x-new-api-task-id': 'owned-public-task' }),
      data: { id: 'provider-private-job', status: 'queued' },
    }
  }

  await expect(
    generateVideo(payload, controller.signal)
  ).resolves.toMatchObject({
    task_id: 'owned-public-task',
  })
  expect(requests).toHaveLength(1)
  expect(requests[0]).toMatchObject({
    url: '/pg/videos/generations',
    method: 'post',
    withCredentials: true,
    signal: controller.signal,
  })
  expect(requests[0].headers.get('Authorization')).toBe(
    `Bearer ${bundle.access_token}`
  )
  expect(JSON.parse(String(requests[0].data))).toEqual(payload)
})

it('polls accepted Studio history with the current session without issuing another billable submission', async () => {
  const requests: InternalAxiosRequestConfig[] = []
  const item: StudioItem = {
    id: 'async-owned',
    mode: 'video',
    prompt: 'blue',
    status: 'pending',
    createdAt: 1000,
    settings: { model: 'seedance-2.0-fast' },
    urls: [],
    taskId: 'owned-public-task',
    serverManaged: true,
  }
  api.defaults.adapter = async (config) => {
    requests.push(config)
    if (config.method === 'post') {
      expect(config.headers.get('Authorization')).toBe(
        `Bearer ${bundle.access_token}`
      )
      useAuthStore.getState().auth.setBundle({
        ...bundle,
        access_token: 'rotated-dashboard-fixture',
      })
      return {
        config,
        status: 202,
        statusText: 'Accepted',
        headers: new AxiosHeaders(),
        data: { success: true, studio_item_id: item.id },
      }
    }
    expect(config.url).toBe('/api/studio/items')
    expect(config.params).toEqual({ item_id: item.id })
    expect(config.withCredentials).toBe(true)
    expect(config.headers.get('Authorization')).toBe(
      'Bearer rotated-dashboard-fixture'
    )
    return {
      config,
      status: 200,
      statusText: 'OK',
      headers: new AxiosHeaders(),
      data: {
        success: true,
        data: { items: [{ item_id: item.id, payload: item }] },
      },
    }
  }

  await expect(
    generateVideo({
      model: 'seedance-2.0-fast',
      prompt: 'blue',
      metadata: { studio_async: true, studio_item_id: item.id },
    })
  ).resolves.toEqual({ task_id: 'owned-public-task' })
  expect(requests.map((request) => request.method)).toEqual(['post', 'get'])
})

it('surfaces an unauthorized response instead of retrying through a public or API-key route', async () => {
  useAuthStore.getState().auth.reset()
  const requests: InternalAxiosRequestConfig[] = []
  api.defaults.adapter = async (config) => {
    requests.push(config)
    throw new AxiosError(
      'Authentication required',
      'ERR_BAD_REQUEST',
      config,
      undefined,
      {
        config,
        status: 401,
        statusText: 'Unauthorized',
        headers: new AxiosHeaders(),
        data: { error: 'Authentication required', error_code: 'unauthorized' },
      }
    )
  }

  await expect(
    generateVideo({
      model: 'seedance-2.0-fast',
      prompt: 'blue',
      metadata: { studio_async: true, studio_item_id: 'not-accepted' },
    })
  ).rejects.toMatchObject({ response: { status: 401 } })
  expect(requests).toHaveLength(1)
  expect(requests[0].url).toBe('/pg/videos/generations')
  expect(requests[0].headers.get('Authorization')).toBeUndefined()
})
