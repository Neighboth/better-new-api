/*
Copyright (C) 2023-2026 QuantumNous
This program is free software licensed under the GNU Affero General Public License.
*/
import type { ComponentType } from 'react'
import { IconDeepgram } from './deepgram'

export const CHANNEL_BRAND_ICONS: Record<
  string,
  ComponentType<{ size?: number }>
> = {
  OrcaRouter: IconOrcaRouter,
  Numes: IconNumes,
  SalgRouter: IconSalgRouter,
  Freepi: IconFreepi,
  SandBase: IconSandBase,
  WowRouter: IconWowRouter,
  TokenRouter: IconTokenRouter,
  Requesty: IconRequesty,
  NvidiaNIM: IconNvidiaNIM,
  Routeway: IconRouteway,
  Plugsky: IconPlugsky,
  Meganova: IconMeganova,
  PawanKrd: IconPawanKrd,
  RoutMy: IconRoutMy,
  ExosAI: IconExosAI,
  LLMAPI: IconLLMAPI,
  TrustedRouter: IconTrustedRouter,
  NanoGPT: IconNanoGPT,
  TogetherAI: IconTogetherAI,
  FireworksAI: IconFireworksAI,
  Cerebras: IconCerebras,
  SambaNova: IconSambaNova,
  Hyperbolic: IconHyperbolic,
  Nebius: IconNebius,
  Chutes: IconChutes,
  VeniceAI: IconVeniceAI,
  Featherless: IconFeatherless,
  AIMLAPI: IconAIMLAPI,
  Portkey: IconPortkey,
  HeliconeGateway: IconHeliconeGateway,
  VercelAIGateway: IconVercelAIGateway,
  Opper: IconOpper,
  LLM7: IconLLM7,
  GLHF: IconGLHF,
  Deepgram: IconDeepgram,
}

function IconOrcaRouter({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/orcarouter-ai.png'
      alt='OrcaRouter'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconNumes({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/numes-ai.png'
      alt='Numes'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconSalgRouter({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/ai-salgr-top.svg'
      alt='SalgRouter'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconFreepi({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/freepi-ai.png'
      alt='Freepi'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconSandBase({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/sandbase-ai.png'
      alt='SandBase'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconWowRouter({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/wowrouter-org.png'
      alt='WowRouter'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconTokenRouter({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/tokenrouter-io.png'
      alt='TokenRouter'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconRequesty({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/requesty-ai.png'
      alt='Requesty AI'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconNvidiaNIM({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/nvidia-com.png'
      alt='NVIDIA NIM'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconRouteway({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/routeway-ai.png'
      alt='Routeway'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconPlugsky({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/plugsky-com.png'
      alt='Plugsky'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconMeganova({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/meganova-ai.png'
      alt='Meganova.ai'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconPawanKrd({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/pawan-krd.png'
      alt='Pawan.Krd'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconRoutMy({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/rout-my.png'
      alt='Rout.my'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconExosAI({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/exosai-tech.png'
      alt='ExosAI'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconLLMAPI({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/llmapi-ai.png'
      alt='LLM API'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconTrustedRouter({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/trustedrouter-com.png'
      alt='TrustedRouter'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconNanoGPT({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/nano-gpt-com.png'
      alt='NanoGPT'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconTogetherAI({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/together-ai.png'
      alt='Together AI'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconFireworksAI({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/fireworks-ai.png'
      alt='Fireworks AI'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconCerebras({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/cerebras-ai.png'
      alt='Cerebras'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconSambaNova({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/sambanova-ai.png'
      alt='SambaNova'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconHyperbolic({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/hyperbolic-xyz.png'
      alt='Hyperbolic'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconNebius({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/nebius-com.png'
      alt='Nebius'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconChutes({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/chutes-ai.png'
      alt='Chutes'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconVeniceAI({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/venice-ai.png'
      alt='Venice AI'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconFeatherless({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/featherless-ai.png'
      alt='Featherless'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconAIMLAPI({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/aimlapi-com.png'
      alt='AIML API'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconPortkey({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/portkey-ai.png'
      alt='Portkey'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconHeliconeGateway({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/helicone-ai.png'
      alt='Helicone AI Gateway'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconVercelAIGateway({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/vercel-com.png'
      alt='Vercel AI Gateway'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconOpper({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/opper-ai.png'
      alt='Opper'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconLLM7({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/llm7-io.png'
      alt='LLM7.io'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}

function IconGLHF({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/glhf-chat.png'
      alt='GLHF.chat'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}
