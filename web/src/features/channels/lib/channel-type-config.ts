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
import { CHANNEL_TYPES } from '../constants'

// ============================================================================
// Channel Type Configuration
// ============================================================================

export interface ChannelTypeConfig {
  id: number
  name: string
  icon: string
  defaultBaseUrl?: string
  requiresOrganization?: boolean
  requiresRegion?: boolean
  supportedModels?: string[]
  hints?: {
    baseUrl?: string
    key?: string
    models?: string
    other?: string
  }
  validation?: {
    keyFormat?: RegExp
    keyMinLength?: number
  }
}

/**
 * Configuration for each channel type
 */
export const CHANNEL_TYPE_CONFIGS: Record<number, ChannelTypeConfig> = {
  1: {
    id: 1,
    name: CHANNEL_TYPES[1],
    icon: 'openai',
    defaultBaseUrl: 'https://api.openai.com',
    requiresOrganization: true,
    hints: {
      baseUrl: 'Default: https://api.openai.com',
      key: 'Format: sk-...',
      models: 'gpt-4,gpt-4-turbo,gpt-3.5-turbo',
    },
    validation: {
      keyFormat: /^sk-/,
      keyMinLength: 20,
    },
  },
  3: {
    id: 3,
    name: CHANNEL_TYPES[3],
    icon: 'azure',
    requiresRegion: true,
    hints: {
      baseUrl: 'Azure OpenAI Endpoint',
      key: 'Azure API Key',
      models: 'Deployment names',
    },
  },
  14: {
    id: 14,
    name: CHANNEL_TYPES[14],
    icon: 'anthropic',
    defaultBaseUrl: 'https://api.anthropic.com',
    hints: {
      key: 'Format: sk-ant-...',
      models: 'claude-3-opus,claude-3-sonnet,claude-3-haiku',
    },
  },
  24: {
    id: 24,
    name: CHANNEL_TYPES[24],
    icon: 'google',
    hints: {
      key: 'Google API Key',
      models: 'gemini-pro,gemini-pro-vision',
    },
  },
  41: {
    id: 41,
    name: CHANNEL_TYPES[41],
    icon: 'google',
    requiresRegion: true,
    hints: {
      key: 'Service account JSON or API key',
      models: 'gemini-pro,gemini-1.5-pro',
      other: 'Region config: {"default": "us-central1"}',
    },
  },
  43: {
    id: 43,
    name: CHANNEL_TYPES[43],
    icon: 'deepseek',
    defaultBaseUrl: 'https://api.deepseek.com',
    hints: {
      key: 'DeepSeek API Key',
      models: 'deepseek-chat,deepseek-coder',
    },
  },
  20: {
    id: 20,
    name: CHANNEL_TYPES[20],
    icon: 'openrouter',
    defaultBaseUrl: 'https://openrouter.ai/api',
    hints: {
      key: 'OpenRouter API Key',
      models: 'Use model IDs from OpenRouter',
    },
  },
  56: {
    id: 56,
    name: CHANNEL_TYPES[56],
    icon: 'replicate',
    defaultBaseUrl: 'https://api.replicate.com',
    hints: {
      key: 'Replicate API Token',
      models: 'Replicate model IDs',
      baseUrl: 'Default: https://api.replicate.com',
    },
  },
  58: {
    id: 58,
    name: CHANNEL_TYPES[58],
    icon: 'newapi',
    hints: {
      baseUrl: 'Fallback base URL',
      key: 'Used by route auth templates',
      models: 'Models exposed by this channel',
    },
  },
  57: {
    id: 57,
    name: CHANNEL_TYPES[57],
    icon: 'openai',
    defaultBaseUrl: 'https://chatgpt.com',
    hints: {
      baseUrl: 'Default: https://chatgpt.com',
      key: 'Codex OAuth JSON ({"access_token":"...","account_id":"..."})',
      models:
        'gpt-5.4,gpt-5.4-pro,gpt-5.4-mini,gpt-5.3-codex,gpt-5.2-codex,gpt-5.1-codex,gpt-5.1-codex-max,gpt-5.1-codex-mini,gpt-5-codex,codex-mini,o3-mini,gpt-4o,chatgpt-4o-latest',
    },
  },
  59: {
    id: 59,
    name: CHANNEL_TYPES[59],
    icon: 'Sub2API',
    hints: {
      baseUrl: 'Sub2API gateway base URL',
      key: 'Sub2API API Key',
      models: 'Models fetched from upstream /v1/models',
    },
  },
  60: {
    id: 60,
    name: CHANNEL_TYPES[60],
    icon: 'NewAPI',
    hints: {
      baseUrl: 'Base URL is required for this channel type',
      key: 'Enter API key for this channel',
      models: 'Models',
    },
  },
  61: {
    id: 61,
    name: CHANNEL_TYPES[61],
    icon: 'google',
    defaultBaseUrl: 'https://cloudcode-pa.googleapis.com',
    hints: {
      baseUrl: 'Default: https://cloudcode-pa.googleapis.com (Prod) or https://daily-cloudcode-pa.googleapis.com (Sandbox)',
      key: 'Provide a Google Antigravity JSON key or sign in with OAuth',
      models:
        'gemini-2.5-flash,gemini-2.5-flash-thinking,claude-sonnet-4-5,gemini-2.5-pro,claude-opus-4-6-thinking,claude-opus-4-6,claude-opus-4-5-thinking,claude-sonnet-4-6,claude-sonnet-4-5-thinking,claude-3-7-sonnet,claude-3-5-sonnet,gemini-2.5-flash-lite,gemini-3-flash,gemini-3-pro-high,gemini-3-pro-low,gemini-3-pro-image,gpt-oss-120b-medium',
    },
  },
  62: {
    id: 62,
    name: CHANNEL_TYPES[62],
    icon: 'Agnes',
    defaultBaseUrl: 'https://api.agnes-ai.com',
    hints: {
      baseUrl: 'Default: https://api.agnes-ai.com',
      key: 'Agnes AI API Key (sk-...)',
      models: 'agnes-video-2.5-flash,agnes-video-2.5',
    },
  },
  63: {
    id: 63,
    name: CHANNEL_TYPES[63],
    icon: 'DeepSeek',
    defaultBaseUrl: 'https://chat.deepseek.com',
    hints: {
      baseUrl: 'Default: https://chat.deepseek.com',
      key: 'DeepSeek userToken',
      models: 'deepseek-chat,deepseek-reasoner',
    },
  },
  64: {
    id: 64,
    name: CHANNEL_TYPES[64],
    icon: 'Aepi',
    defaultBaseUrl: 'https://videoapi.aerobox.eu.cc',
    hints: {
      baseUrl: 'Default: https://videoapi.aerobox.eu.cc',
      key: 'Aepi API Key (sk_live_...) veya Session Cookie',
      models:
        'seedance-2.5,seedance-2.0-fast,seedance-2.0,seedance-2.0-mini,seedance-2.5-flash,minimax-h3,minimax-h3-max,minimax-h3-max-turbo,minimax-hailuo-2.3,wan-3.0,wan-3.0-prime,wan-2.7,wan-2.6,flux-3,flux-3-max,veo-3.1-fast,veo-3.1,kling-v3-turbo,kling-4.0,kling-4.0-flash,kling-3.0,kling-o3-omni,kling-2.6,grok-video-1.5,grok-video-1.5-lite,grok,ltx-2.5-pro,ltx-2.5-fast,runway-gen-4.5,gemini-omni-flash,gemini-omni-flash-1.1,gemini-omni-flash-1.2,adobe-firefly,pixverse-v6,pika-2.2,nano-banana-2.1,nano-banana-pro,nano-banana-2,nano-banana,gpt-image-2.6-sunburst,gpt-image-2.6-flare,gpt-image-2.5-sunburst,gpt-image-2.5-flare,gpt-image-2,seedream-5.5,seedream-5.0-pro,seedream-5.0-flash,flux-3-image,flux-3-klein,flux-2,ideogram-4.5,ideogram-4.0,recraft-v4.1,recraft-v4.1-pro,midjourney-v7,dalle,meta-muse-image,minimax-h3-image',
    },
  },
  65: {
    id: 65,
    name: CHANNEL_TYPES[65],
    icon: 'OpenCode',
    defaultBaseUrl: 'https://opencode.ai/inference/openai',
    hints: {
      baseUrl: 'Default: https://opencode.ai/inference/openai (or http://localhost:4096 for local server)',
      key: 'Not required for free models or local server',
      models: 'mimo-v2.6-flash-free,deepseek-v4.1-flash-free,glm-5.3-flash-free',
    },
  },
  66: {
    id: 66,
    name: CHANNEL_TYPES[66],
    icon: 'Groq',
    defaultBaseUrl: 'https://api.groq.com/openai',
    hints: {
      baseUrl: 'Default: https://api.groq.com/openai',
      key: 'Groq API Key (gsk_...)',
      models: 'openai/gpt-oss-120b,openai/gpt-oss-20b,llama-3.3-70b-versatile',
    },
  },
  67: {
    id: 67,
    name: CHANNEL_TYPES[67],
    icon: 'Claude',
    defaultBaseUrl: 'https://api.anthropic.com',
    hints: {
      baseUrl: 'Default: https://api.anthropic.com',
      key: 'Çok anahtarlı: {"access_token":"sk-ant-oat01-...","refresh_token":"sk-ant-ort01-...","expired":"2026-11-20T10:00:00Z"} ya da tek access token',
      models: 'claude-opus-4-8,claude-opus-5,claude-opus-5-5,claude-sonnet-4-6,claude-sonnet-5,claude-haiku-5-5',
    },
  },
  68: {
    id: 68,
    name: CHANNEL_TYPES[68],
    icon: 'Kilo',
    defaultBaseUrl: 'https://ai-gateway.kilo.ai/api',
    hints: {
      baseUrl: 'Default: https://ai-gateway.kilo.ai/api',
      key: 'Keyless (Anonymous)',
      models: 'kilo-auto/free,nvidia/nemotron-3.5-super-vl:free,baidu/ernie-5.5-flash-preview:free',
    },
  },
  69: {
    id: 69,
    name: CHANNEL_TYPES[69],
    icon: 'OvhCloud',
    defaultBaseUrl: 'https://oai.endpoints.kepler.ai.cloud.ovh.net',
    hints: {
      baseUrl: 'Default: https://oai.endpoints.kepler.ai.cloud.ovh.net (no /v1 suffix)',
      key: 'Keyless (Anonymous)',
      models: 'Fetch Models lists only the models whose price is completely 0',
    },
  },
  70: {
    id: 70,
    name: CHANNEL_TYPES[70],
    icon: 'OrcaRouter',
    defaultBaseUrl: 'https://api.orcarouter.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.orcarouter.ai/v1',
      key: 'OrcaRouter API Key',
      models: 'Use model IDs from OrcaRouter',
    },
  },
  71: {
    id: 71,
    name: CHANNEL_TYPES[71],
    icon: 'Numes',
    defaultBaseUrl: 'https://api.numes.ai/api/v1',
    hints: {
      baseUrl: 'Default: https://api.numes.ai/api/v1',
      key: 'Numes API Key',
      models: 'Use model IDs from Numes',
    },
  },
  72: {
    id: 72,
    name: CHANNEL_TYPES[72],
    icon: 'SalgRouter',
    defaultBaseUrl: 'https://api.ai.salgr.top/v1',
    hints: {
      baseUrl: 'Default: https://api.ai.salgr.top/v1',
      key: 'SalgRouter API Key',
      models: 'Use model IDs from SalgRouter',
    },
  },
  73: {
    id: 73,
    name: CHANNEL_TYPES[73],
    icon: 'Freepi',
    defaultBaseUrl: 'https://inference.freepi.ai/v1',
    hints: {
      baseUrl: 'Default: https://inference.freepi.ai/v1',
      key: 'Freepi API Key',
      models: 'Use model IDs from Freepi',
    },
  },
  74: {
    id: 74,
    name: CHANNEL_TYPES[74],
    icon: 'SandBase',
    defaultBaseUrl: 'https://api.sandbase.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.sandbase.ai/v1',
      key: 'SandBase API Key',
      models: 'Use model IDs from SandBase',
    },
  },
  75: {
    id: 75,
    name: CHANNEL_TYPES[75],
    icon: 'WowRouter',
    defaultBaseUrl: 'https://api.wowrouter.org/v1',
    hints: {
      baseUrl: 'Default: https://api.wowrouter.org/v1',
      key: 'WowRouter API Key',
      models: 'Use model IDs from WowRouter',
    },
  },
  76: {
    id: 76,
    name: CHANNEL_TYPES[76],
    icon: 'TokenRouter',
    defaultBaseUrl: 'https://api.tokenrouter.io/v1',
    hints: {
      baseUrl: 'Default: https://api.tokenrouter.io/v1',
      key: 'TokenRouter API Key',
      models: 'Use model IDs from TokenRouter',
    },
  },
  77: {
    id: 77,
    name: CHANNEL_TYPES[77],
    icon: 'Requesty',
    defaultBaseUrl: 'https://router.requesty.ai/v1',
    hints: {
      baseUrl: 'Default: https://router.requesty.ai/v1',
      key: 'Requesty AI API Key',
      models: 'Use model IDs from Requesty AI',
    },
  },
  78: {
    id: 78,
    name: CHANNEL_TYPES[78],
    icon: 'NvidiaNIM',
    defaultBaseUrl: 'https://integrate.api.nvidia.com/v1',
    hints: {
      baseUrl: 'Default: https://integrate.api.nvidia.com/v1',
      key: 'NVIDIA NIM API Key',
      models: 'Use model IDs from NVIDIA NIM',
    },
  },
  79: {
    id: 79,
    name: CHANNEL_TYPES[79],
    icon: 'Routeway',
    defaultBaseUrl: 'https://api.routeway.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.routeway.ai/v1',
      key: 'Routeway API Key',
      models: 'Use model IDs from Routeway',
    },
  },
  80: {
    id: 80,
    name: CHANNEL_TYPES[80],
    icon: 'Plugsky',
    defaultBaseUrl: 'https://api.plugsky.com/v1',
    hints: {
      baseUrl: 'Default: https://api.plugsky.com/v1',
      key: 'Plugsky API Key',
      models: 'Use model IDs from Plugsky',
    },
  },
  81: {
    id: 81,
    name: CHANNEL_TYPES[81],
    icon: 'Meganova',
    defaultBaseUrl: 'https://api.meganova.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.meganova.ai/v1',
      key: 'Meganova.ai API Key',
      models: 'Use model IDs from Meganova.ai',
    },
  },
  82: {
    id: 82,
    name: CHANNEL_TYPES[82],
    icon: 'PawanKrd',
    defaultBaseUrl: 'https://api.pawan.krd/v1',
    hints: {
      baseUrl: 'Default: https://api.pawan.krd/v1',
      key: 'Pawan.Krd API Key',
      models: 'Use model IDs from Pawan.Krd',
    },
  },
  83: {
    id: 83,
    name: CHANNEL_TYPES[83],
    icon: 'RoutMy',
    defaultBaseUrl: 'https://api.rout.my/v1',
    hints: {
      baseUrl: 'Default: https://api.rout.my/v1',
      key: 'Rout.my API Key',
      models: 'Use model IDs from Rout.my',
    },
  },
  84: {
    id: 84,
    name: CHANNEL_TYPES[84],
    icon: 'ExosAI',
    defaultBaseUrl: 'https://api.exosai.tech/v1',
    hints: {
      baseUrl: 'Default: https://api.exosai.tech/v1',
      key: 'ExosAI API Key',
      models: 'Use model IDs from ExosAI',
    },
  },
  85: {
    id: 85,
    name: CHANNEL_TYPES[85],
    icon: 'LLMAPI',
    defaultBaseUrl: 'https://api.llmapi.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.llmapi.ai/v1',
      key: 'LLM API API Key',
      models: 'Use model IDs from LLM API',
    },
  },
  86: {
    id: 86,
    name: CHANNEL_TYPES[86],
    icon: 'TrustedRouter',
    defaultBaseUrl: 'https://api.trustedrouter.com/v1',
    hints: {
      baseUrl: 'Default: https://api.trustedrouter.com/v1',
      key: 'TrustedRouter API Key',
      models: 'Use model IDs from TrustedRouter',
    },
  },
  87: {
    id: 87,
    name: CHANNEL_TYPES[87],
    icon: 'NanoGPT',
    defaultBaseUrl: 'https://nano-gpt.com/api/v1',
    hints: {
      baseUrl: 'Default: https://nano-gpt.com/api/v1',
      key: 'NanoGPT API Key',
      models: 'Use model IDs from NanoGPT',
    },
  },
  88: {
    id: 88,
    name: CHANNEL_TYPES[88],
    icon: 'TogetherAI',
    defaultBaseUrl: 'https://api.together.xyz/v1',
    hints: {
      baseUrl: 'Default: https://api.together.xyz/v1',
      key: 'Together AI API Key',
      models: 'Use model IDs from Together AI',
    },
  },
  89: {
    id: 89,
    name: CHANNEL_TYPES[89],
    icon: 'FireworksAI',
    defaultBaseUrl: 'https://api.fireworks.ai/inference/v1',
    hints: {
      baseUrl: 'Default: https://api.fireworks.ai/inference/v1',
      key: 'Fireworks AI API Key',
      models: 'Use model IDs from Fireworks AI',
    },
  },
  90: {
    id: 90,
    name: CHANNEL_TYPES[90],
    icon: 'Cerebras',
    defaultBaseUrl: 'https://api.cerebras.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.cerebras.ai/v1',
      key: 'Cerebras API Key',
      models: 'Use model IDs from Cerebras',
    },
  },
  91: {
    id: 91,
    name: CHANNEL_TYPES[91],
    icon: 'SambaNova',
    defaultBaseUrl: 'https://api.sambanova.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.sambanova.ai/v1',
      key: 'SambaNova API Key',
      models: 'Use model IDs from SambaNova',
    },
  },
  92: {
    id: 92,
    name: CHANNEL_TYPES[92],
    icon: 'Hyperbolic',
    defaultBaseUrl: 'https://api.hyperbolic.xyz/v1',
    hints: {
      baseUrl: 'Default: https://api.hyperbolic.xyz/v1',
      key: 'Hyperbolic API Key',
      models: 'Use model IDs from Hyperbolic',
    },
  },
  93: {
    id: 93,
    name: CHANNEL_TYPES[93],
    icon: 'Nebius',
    defaultBaseUrl: 'https://api.studio.nebius.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.studio.nebius.ai/v1',
      key: 'Nebius API Key',
      models: 'Use model IDs from Nebius',
    },
  },
  94: {
    id: 94,
    name: CHANNEL_TYPES[94],
    icon: 'Chutes',
    defaultBaseUrl: 'https://llm.chutes.ai/v1',
    hints: {
      baseUrl: 'Default: https://llm.chutes.ai/v1',
      key: 'Chutes API Key',
      models: 'Use model IDs from Chutes',
    },
  },
  95: {
    id: 95,
    name: CHANNEL_TYPES[95],
    icon: 'VeniceAI',
    defaultBaseUrl: 'https://api.venice.ai/api/v1',
    hints: {
      baseUrl: 'Default: https://api.venice.ai/api/v1',
      key: 'Venice AI API Key',
      models: 'Use model IDs from Venice AI',
    },
  },
  96: {
    id: 96,
    name: CHANNEL_TYPES[96],
    icon: 'Featherless',
    defaultBaseUrl: 'https://api.featherless.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.featherless.ai/v1',
      key: 'Featherless API Key',
      models: 'Use model IDs from Featherless',
    },
  },
  97: {
    id: 97,
    name: CHANNEL_TYPES[97],
    icon: 'AIMLAPI',
    defaultBaseUrl: 'https://api.aimlapi.com/v1',
    hints: {
      baseUrl: 'Default: https://api.aimlapi.com/v1',
      key: 'AIML API API Key',
      models: 'Use model IDs from AIML API',
    },
  },
  98: {
    id: 98,
    name: CHANNEL_TYPES[98],
    icon: 'Portkey',
    defaultBaseUrl: 'https://api.portkey.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.portkey.ai/v1',
      key: 'Portkey API Key',
      models: 'Use model IDs from Portkey',
    },
  },
  99: {
    id: 99,
    name: CHANNEL_TYPES[99],
    icon: 'HeliconeGateway',
    defaultBaseUrl: 'https://ai-gateway.helicone.ai/v1',
    hints: {
      baseUrl: 'Default: https://ai-gateway.helicone.ai/v1',
      key: 'Helicone AI Gateway API Key',
      models: 'Use model IDs from Helicone AI Gateway',
    },
  },
  100: {
    id: 100,
    name: CHANNEL_TYPES[100],
    icon: 'VercelAIGateway',
    defaultBaseUrl: 'https://ai-gateway.vercel.sh/v1',
    hints: {
      baseUrl: 'Default: https://ai-gateway.vercel.sh/v1',
      key: 'Vercel AI Gateway API Key',
      models: 'Use model IDs from Vercel AI Gateway',
    },
  },
  101: {
    id: 101,
    name: CHANNEL_TYPES[101],
    icon: 'Opper',
    defaultBaseUrl: 'https://api.opper.ai/v1',
    hints: {
      baseUrl: 'Default: https://api.opper.ai/v1',
      key: 'Opper API Key',
      models: 'Use model IDs from Opper',
    },
  },
  102: {
    id: 102,
    name: CHANNEL_TYPES[102],
    icon: 'LLM7',
    defaultBaseUrl: 'https://api.llm7.io/v1',
    hints: {
      baseUrl: 'Default: https://api.llm7.io/v1',
      key: 'LLM7.io API Key',
      models: 'Use model IDs from LLM7.io',
    },
  },
  103: {
    id: 103,
    name: CHANNEL_TYPES[103],
    icon: 'GLHF',
    defaultBaseUrl: 'https://glhf.chat/api/openai/v1',
    hints: {
      baseUrl: 'Default: https://glhf.chat/api/openai/v1',
      key: 'GLHF.chat API Key',
      models: 'Use model IDs from GLHF.chat',
    },
  },
  104: {
    id: 104,
    name: CHANNEL_TYPES[104],
    icon: 'Deepgram',
    defaultBaseUrl: 'https://api.deepgram.com/v1',
    hints: {
      baseUrl: 'Default: https://api.deepgram.com/v1',
      key: 'DeepGram API Key',
      models: 'Nova / Aura TTS and Whisper / Deepgram STT models',
    },
  },
}

/**
 * Get configuration for a channel type
 */
export function getChannelTypeConfig(type: number): ChannelTypeConfig {
  return (
    CHANNEL_TYPE_CONFIGS[type] || {
      id: type,
      name: CHANNEL_TYPES[type as keyof typeof CHANNEL_TYPES] || 'Unknown',
      icon: 'openai',
    }
  )
}

/**
 * Check if channel type requires organization field
 */
export function requiresOrganization(type: number): boolean {
  return CHANNEL_TYPE_CONFIGS[type]?.requiresOrganization || false
}

/**
 * Check if channel type requires region configuration
 */
export function requiresRegion(type: number): boolean {
  return CHANNEL_TYPE_CONFIGS[type]?.requiresRegion || false
}

/**
 * Get default base URL for channel type
 */
export function getDefaultBaseUrl(type: number): string {
  return CHANNEL_TYPE_CONFIGS[type]?.defaultBaseUrl || ''
}

/**
 * Get hints for channel type
 */
export function getChannelTypeHints(type: number) {
  return CHANNEL_TYPE_CONFIGS[type]?.hints || {}
}

/**
 * Validate API key format for channel type
 */
export function validateKeyFormat(type: number, key: string): boolean {
  const config = CHANNEL_TYPE_CONFIGS[type]
  if (!config?.validation) return true

  const { keyFormat, keyMinLength } = config.validation

  if (keyMinLength && key.length < keyMinLength) {
    return false
  }

  if (keyFormat && !keyFormat.test(key)) {
    return false
  }

  return true
}
