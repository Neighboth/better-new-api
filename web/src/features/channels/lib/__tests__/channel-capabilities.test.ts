import { describe, expect, test } from 'vitest'

import type { Channel } from '../../types'
import {
  isEndpointAllowedByCapabilities,
  parseChannelCapabilities,
} from '../channel-capabilities'
import {
  buildSettingJSON,
  channelFormSchema,
  transformChannelToFormDefaults,
} from '../channel-form'

describe('parseChannelCapabilities', () => {
  test('returns empty capabilities for missing or invalid setting JSON', () => {
    expect(parseChannelCapabilities(null)).toEqual({})
    expect(parseChannelCapabilities('not json')).toEqual({})
    expect(parseChannelCapabilities('{}')).toEqual({})
  })

  test('normalizes both endpoint mode away and keeps valid fields', () => {
    const setting = JSON.stringify({
      capabilities: {
        endpoint_mode: 'both',
        stream_only: true,
        agent_only: true,
        max_context_tokens: 128000,
      },
    })
    expect(parseChannelCapabilities(setting)).toEqual({
      stream_only: true,
      agent_only: true,
      max_context_tokens: 128000,
    })
  })

  test('ignores invalid max context values', () => {
    expect(
      parseChannelCapabilities(
        JSON.stringify({ capabilities: { max_context_tokens: -5 } })
      )
    ).toEqual({})
    expect(
      parseChannelCapabilities(
        JSON.stringify({ capabilities: { max_context_tokens: 1.5 } })
      )
    ).toEqual({})
  })
})

describe('isEndpointAllowedByCapabilities', () => {
  test('chat only hides responses endpoints but keeps auto and chat endpoints', () => {
    const caps = { endpoint_mode: 'chat_only' as const }
    expect(isEndpointAllowedByCapabilities('auto', caps)).toBe(true)
    expect(isEndpointAllowedByCapabilities('openai', caps)).toBe(true)
    expect(isEndpointAllowedByCapabilities('anthropic', caps)).toBe(true)
    expect(isEndpointAllowedByCapabilities('openai-response', caps)).toBe(false)
    expect(
      isEndpointAllowedByCapabilities('openai-response-compact', caps)
    ).toBe(false)
    expect(isEndpointAllowedByCapabilities('embeddings', caps)).toBe(false)
  })

  test('responses only hides chat endpoints and keeps responses endpoints', () => {
    const caps = { endpoint_mode: 'responses_only' as const }
    expect(isEndpointAllowedByCapabilities('auto', caps)).toBe(true)
    expect(isEndpointAllowedByCapabilities('openai-response', caps)).toBe(true)
    expect(
      isEndpointAllowedByCapabilities('openai-response-compact', caps)
    ).toBe(true)
    expect(isEndpointAllowedByCapabilities('openai', caps)).toBe(false)
    expect(isEndpointAllowedByCapabilities('anthropic', caps)).toBe(false)
  })
})

describe('channel form capabilities serialization', () => {
  const baseChannel = {
    id: 1,
    type: 1,
    name: 'cap-channel',
    base_url: 'https://example.com',
    models: 'gpt-4o',
    group: 'default',
    setting: '',
    settings: '{}',
    status: 1,
    channel_info: {
      is_multi_key: false,
      multi_key_size: 0,
      multi_key_mode: 'random',
    },
  } as unknown as Channel

  test('round-trips capability fields through form defaults and setting JSON', () => {
    const setting = JSON.stringify({
      capabilities: {
        endpoint_mode: 'responses_only',
        stream_only: true,
        agent_only: true,
        max_context_tokens: 65536,
      },
    })
    const defaults = transformChannelToFormDefaults({
      ...baseChannel,
      setting,
    })
    expect(defaults.capabilities_endpoint_mode).toBe('responses_only')
    expect(defaults.capabilities_stream_only).toBe(true)
    expect(defaults.capabilities_agent_only).toBe(true)
    expect(defaults.capabilities_max_context_tokens).toBe(65536)

    const built = JSON.parse(buildSettingJSON(defaults))
    expect(built.capabilities).toEqual({
      endpoint_mode: 'responses_only',
      stream_only: true,
      agent_only: true,
      max_context_tokens: 65536,
    })
  })

  test('omits default capability values from setting JSON', () => {
    const defaults = transformChannelToFormDefaults(baseChannel)
    const built = JSON.parse(buildSettingJSON(defaults))
    expect(built.capabilities).toBeUndefined()
  })

  test('round-trips client profile and custom headers through setting JSON', () => {
    const setting = JSON.stringify({
      client_profile: 'codex-windows-v0.55.0',
      client_headers: {
        'User-Agent': 'My Agent/1.0',
        'X-Client-Name': 'My App',
        'X-Trace': '{client_header:X-Trace}',
      },
    })
    const defaults = transformChannelToFormDefaults({
      ...baseChannel,
      setting,
    })
    expect(defaults.client_profiles).toEqual([
      'codex-windows-v0.55.0',
      'custom',
    ])
    expect(defaults.client_user_agent).toBe('My Agent/1.0')
    expect(JSON.parse(defaults.client_headers ?? '')).toEqual({
      'X-Client-Name': 'My App',
      'X-Trace': '{client_header:X-Trace}',
    })

    const built = JSON.parse(buildSettingJSON(defaults))
    expect(built.client_profiles).toEqual(['codex-windows-v0.55.0'])
    expect(built.client_headers).toEqual({
      'User-Agent': 'My Agent/1.0',
      'X-Client-Name': 'My App',
      'X-Trace': '{client_header:X-Trace}',
    })
  })

  test('supports multi-select profiles and custom user agent overrides', () => {
    const defaults = transformChannelToFormDefaults({
      ...baseChannel,
      setting: JSON.stringify({
        client_profiles: [
          'codex-windows-v0.55.0',
          'roo-code-v3.30.0',
          'custom',
        ],
        client_headers: { 'X-Client-Name': 'My App' },
      }),
    })
    expect(defaults.client_profiles).toEqual([
      'codex-windows-v0.55.0',
      'roo-code-v3.30.0',
      'custom',
    ])
    const built = JSON.parse(
      buildSettingJSON({
        ...defaults,
        client_user_agent: 'Custom Agent/2.0',
      })
    )
    expect(built.client_profiles).toEqual([
      'codex-windows-v0.55.0',
      'roo-code-v3.30.0',
    ])
    expect(built.client_headers).toEqual({
      'X-Client-Name': 'My App',
      'User-Agent': 'Custom Agent/2.0',
    })
  })

  test('omits custom profile defaults and rejects invalid header JSON', () => {
    const defaults = transformChannelToFormDefaults(baseChannel)
    expect(defaults.client_profiles).toEqual([])
    const built = JSON.parse(buildSettingJSON(defaults))
    expect(built.client_profiles).toBeUndefined()
    expect(built.client_headers).toBeUndefined()

    const invalid = channelFormSchema.safeParse({
      ...defaults,
      client_headers: '{"X-Test": 42}',
    })
    expect(invalid.success).toBe(false)
  })

  test('forces stream_only on Codex channels', () => {
    const codex = transformChannelToFormDefaults({
      ...baseChannel,
      type: 57,
      setting: JSON.stringify({
        capabilities: { stream_only: false },
      }),
    })
    expect(codex.capabilities_stream_only).toBe(true)
    const built = JSON.parse(buildSettingJSON(codex))
    expect(built.capabilities.stream_only).toBe(true)
  })

  test('rejects out-of-range max context tokens in schema validation', () => {
    const defaults = transformChannelToFormDefaults(baseChannel)
    const result = channelFormSchema.safeParse({
      ...defaults,
      capabilities_max_context_tokens: 2147483648,
    })
    expect(result.success).toBe(false)
    const negative = channelFormSchema.safeParse({
      ...defaults,
      capabilities_max_context_tokens: -1,
    })
    expect(negative.success).toBe(false)
  })
})
