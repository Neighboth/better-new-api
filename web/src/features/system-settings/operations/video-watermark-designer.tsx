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
  Image as ImageIcon,
  ImagePlus,
  Loader2,
  Move,
  RotateCcw,
  RotateCw,
  Save,
  ShieldCheck,
  Sparkles,
  Trash2,
  Type,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { MultiSelect } from '@/components/multi-select'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { IconBadge } from '@/components/ui/icon-badge'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'
import { api } from '@/lib/api'

import { SettingsSection } from '../components/settings-section'
import { SettingsUserSelect } from '../components/settings-user-select'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

export interface VideoWatermarkConfig {
  logo_url: string
  logo_file?: string
  text_file?: string
  combined_file?: string
  logo_grayscale: boolean
  logo_opacity: number
  logo_scale: number
  logo_rotation: number
  logo_x: number
  logo_y: number
  text: string
  text_font_size: number
  text_color: string
  text_grayscale: boolean
  text_mono_shade: 'white' | 'black'
  text_opacity: number
  text_rotation: number
  text_x: number
  text_y: number
  text_shadow: boolean
  layout_mode: 'independent'
  group_x: number
  group_y: number
  group_scale: number
  stamp_width_pct?: number
  logo_width_pct?: number
  text_width_pct?: number
  exempt_models: string[]
  exempt_groups: string[]
  exempt_users: number[]
}

const DEFAULT_WATERMARK_CONFIG: VideoWatermarkConfig = {
  logo_url: '',
  logo_file: '',
  text_file: '',
  combined_file: '',
  logo_grayscale: false,
  logo_opacity: 0.85,
  logo_scale: 12,
  logo_rotation: 0,
  logo_x: 14,
  logo_y: 86,
  text: '',
  text_font_size: 26,
  text_color: '#ffffff',
  text_grayscale: false,
  text_mono_shade: 'white',
  text_opacity: 0.85,
  text_rotation: 0,
  text_x: 84,
  text_y: 86,
  text_shadow: true,
  layout_mode: 'independent',
  group_x: 84,
  group_y: 86,
  group_scale: 26,
  exempt_models: [],
  exempt_groups: [],
  exempt_users: [],
}

function parseWatermarkConfig(raw?: string): VideoWatermarkConfig {
  if (!raw || !raw.trim()) return { ...DEFAULT_WATERMARK_CONFIG }
  try {
    const parsed = JSON.parse(raw) as Partial<VideoWatermarkConfig>
    return {
      ...DEFAULT_WATERMARK_CONFIG,
      ...parsed,
      layout_mode: 'independent',
      exempt_models: Array.isArray(parsed.exempt_models)
        ? parsed.exempt_models
        : [],
      exempt_groups: Array.isArray(parsed.exempt_groups)
        ? parsed.exempt_groups
        : [],
      exempt_users: Array.isArray(parsed.exempt_users)
        ? parsed.exempt_users.filter((id) => Number.isSafeInteger(id) && id > 0)
        : [],
    }
  } catch {
    return { ...DEFAULT_WATERMARK_CONFIG }
  }
}

function convertImageToGrayscaleCanvas(
  img: HTMLImageElement
): HTMLCanvasElement {
  const c = document.createElement('canvas')
  c.width = img.naturalWidth || img.width || 1
  c.height = img.naturalHeight || img.height || 1
  const ctx = c.getContext('2d')
  if (!ctx) return c
  ctx.drawImage(img, 0, 0, c.width, c.height)
  try {
    const imgData = ctx.getImageData(0, 0, c.width, c.height)
    const d = imgData.data
    for (let i = 0; i < d.length; i += 4) {
      const lum = Math.round(0.299 * d[i] + 0.587 * d[i + 1] + 0.114 * d[i + 2])
      d[i] = lum
      d[i + 1] = lum
      d[i + 2] = lum
    }
    ctx.putImageData(imgData, 0, 0)
  } catch {
    // Fallback if canvas tainted by cross-origin URL
  }
  return c
}

function measureTextBlock(
  ctx: CanvasRenderingContext2D,
  text: string,
  fontSize: number
): { lines: string[]; width: number; height: number; lineHeight: number } {
  const lines = text.split(/\r?\n/)
  const lineHeight = Math.round(fontSize * 1.28)
  ctx.font = `700 ${fontSize}px "Inter", "Segoe UI", system-ui, sans-serif`
  let maxW = 0
  for (const line of lines) {
    const m = ctx.measureText(line || ' ')
    if (m.width > maxW) maxW = m.width
  }
  return {
    lines,
    width: Math.max(1, Math.ceil(maxW)),
    height: Math.max(lineHeight, lines.length * lineHeight),
    lineHeight,
  }
}

function renderLogoStamp(
  logoImg: HTMLImageElement,
  cfg: VideoWatermarkConfig,
  refCanvasW: number
): { canvas: HTMLCanvasElement; widthPct: number } {
  const clampedScale = Math.max(1, Math.min(45, cfg.logo_scale || 12))
  const baseW = Math.max(8, Math.round(refCanvasW * (clampedScale / 100)))
  const aspect =
    logoImg.naturalWidth > 0 && logoImg.naturalHeight > 0
      ? logoImg.naturalWidth / logoImg.naturalHeight
      : 1
  const baseH = Math.max(6, Math.round(baseW / aspect))
  const rad = (cfg.logo_rotation * Math.PI) / 180
  const cos = Math.abs(Math.cos(rad))
  const sin = Math.abs(Math.sin(rad))
  const pad = Math.max(4, Math.round(baseW * 0.08))
  const outW = Math.ceil(baseW * cos + baseH * sin) + pad * 2
  const outH = Math.ceil(baseW * sin + baseH * cos) + pad * 2

  const c = document.createElement('canvas')
  c.width = Math.max(4, outW)
  c.height = Math.max(4, outH)
  const ctx = c.getContext('2d')
  if (!ctx) return { canvas: c, widthPct: (c.width / refCanvasW) * 100 }
  ctx.save()
  ctx.globalAlpha = Math.max(0.05, Math.min(1, cfg.logo_opacity))
  ctx.translate(c.width / 2, c.height / 2)
  ctx.rotate(rad)
  const src: CanvasImageSource = cfg.logo_grayscale
    ? convertImageToGrayscaleCanvas(logoImg)
    : logoImg
  ctx.drawImage(src, -baseW / 2, -baseH / 2, baseW, baseH)
  ctx.restore()
  return { canvas: c, widthPct: (c.width / refCanvasW) * 100 }
}

function renderTextStamp(
  cfg: VideoWatermarkConfig,
  refCanvasW: number
): { canvas: HTMLCanvasElement; widthPct: number } | null {
  if (!cfg.text.trim()) return null
  const scaleFactor = refCanvasW / 640
  const fontSize = Math.max(10, Math.round(cfg.text_font_size * scaleFactor))
  const tmp = document.createElement('canvas')
  const tmpCtx = tmp.getContext('2d')
  if (!tmpCtx) return null
  const metrics = measureTextBlock(tmpCtx, cfg.text, fontSize)

  const rad = (cfg.text_rotation * Math.PI) / 180
  const cos = Math.abs(Math.cos(rad))
  const sin = Math.abs(Math.sin(rad))
  const pad = Math.ceil(fontSize * 0.5)
  const outW = Math.ceil(metrics.width * cos + metrics.height * sin) + pad * 2
  const outH = Math.ceil(metrics.width * sin + metrics.height * cos) + pad * 2

  const c = document.createElement('canvas')
  c.width = Math.max(4, outW)
  c.height = Math.max(4, outH)
  const ctx = c.getContext('2d')
  if (!ctx) return null
  ctx.save()
  ctx.globalAlpha = Math.max(0.05, Math.min(1, cfg.text_opacity))
  ctx.translate(c.width / 2, c.height / 2)
  ctx.rotate(rad)
  ctx.font = `700 ${fontSize}px "Inter", "Segoe UI", system-ui, sans-serif`
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  let fillColor = cfg.text_color || '#ffffff'
  if (cfg.text_grayscale) {
    fillColor = cfg.text_mono_shade === 'black' ? '#111111' : '#ffffff'
  }
  if (cfg.text_shadow) {
    ctx.shadowColor =
      fillColor === '#111111' ? 'rgba(255,255,255,0.6)' : 'rgba(0,0,0,0.72)'
    ctx.shadowBlur = Math.max(4, Math.round(fontSize * 0.25))
    ctx.shadowOffsetX = 0
    ctx.shadowOffsetY = Math.max(1, Math.round(fontSize * 0.08))
  }
  ctx.fillStyle = fillColor
  const startY = -((metrics.lines.length - 1) * metrics.lineHeight) / 2
  metrics.lines.forEach((line, idx) => {
    ctx.fillText(line, 0, startY + idx * metrics.lineHeight)
  })
  ctx.restore()
  return { canvas: c, widthPct: (c.width / refCanvasW) * 100 }
}

const PRESETS = [
  { id: 'tl', label: 'Top Left', x: 14, y: 14 },
  { id: 'tr', label: 'Top Right', x: 86, y: 14 },
  { id: 'center', label: 'Center', x: 50, y: 50 },
  { id: 'bl', label: 'Bottom Left', x: 14, y: 86 },
  { id: 'br', label: 'Bottom Right', x: 86, y: 86 },
] as const

export function VideoWatermarkDesigner({
  defaultEnabled,
  defaultConfigRaw,
  onRegisterSave,
}: {
  defaultEnabled: boolean
  defaultConfigRaw?: string
  onRegisterSave?: (save: (() => Promise<boolean>) | null) => void
}) {
  const { t } = useTranslation()
  const updateOptions = useUpdateOptionsBulk()
  const previewCanvasRef = useRef<HTMLCanvasElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)

  const [enabled, setEnabled] = useState(defaultEnabled)
  const [cfg, setCfg] = useState<VideoWatermarkConfig>(() =>
    parseWatermarkConfig(defaultConfigRaw)
  )
  const cfgRef = useRef<VideoWatermarkConfig>(cfg)
  cfgRef.current = cfg
  const enabledRef = useRef<boolean>(enabled)
  enabledRef.current = enabled
  const savingRef = useRef<boolean>(false)
  const [logoImg, setLogoImg] = useState<HTMLImageElement | null>(null)
  const [localLogoDataUrl, setLocalLogoDataUrl] = useState<string>('')
  const [uploadingLogo, setUploadingLogo] = useState(false)
  const [saving, setSaving] = useState(false)
  const [draggingTarget, setDraggingTarget] = useState<null | 'logo' | 'text'>(
    null
  )
  const [activeLayer, setActiveLayer] = useState<'auto' | 'logo' | 'text'>(
    'auto'
  )
  const [editorTab, setEditorTab] = useState<'logo' | 'text' | 'exempt'>('logo')

  useEffect(() => {
    if (savingRef.current) return
    setEnabled(defaultEnabled)
  }, [defaultEnabled])

  useEffect(() => {
    if (savingRef.current) return
    setCfg(parseWatermarkConfig(defaultConfigRaw))
  }, [defaultConfigRaw])

  useEffect(() => {
    const src = localLogoDataUrl || cfg.logo_url
    if (!src) {
      setLogoImg(null)
      return
    }
    let cancelled = false
    const loadImage = (useCors: boolean) => {
      const img = new Image()
      if (useCors && !src.startsWith('data:')) {
        img.crossOrigin = 'anonymous'
      }
      img.onload = () => {
        if (!cancelled) setLogoImg(img)
      }
      img.onerror = () => {
        if (cancelled) return
        if (useCors && !src.startsWith('data:')) {
          loadImage(false)
        } else {
          setLogoImg(null)
        }
      }
      img.src = src
    }
    loadImage(true)
    return () => {
      cancelled = true
    }
  }, [cfg.logo_url, localLogoDataUrl])

  const { modelOptions, modelEmptyText } = useSiteModelOptions()
  const groupsQuery = useQuery({
    queryKey: ['admin-group-list'],
    queryFn: async () => {
      const res = await api.get<{ success: boolean; data?: string[] }>(
        '/api/group/'
      )
      if (!res.data.success) throw new Error(t('Failed to load'))
      return Array.isArray(res.data?.data) ? res.data.data : []
    },
    staleTime: 60_000,
  })

  let groupEmptyText = t('No matching items')
  if (groupsQuery.isPending) groupEmptyText = t('Loading...')
  if (groupsQuery.isError) groupEmptyText = t('Failed to load')

  const groupOptions = useMemo(() => {
    const raw = groupsQuery.data ?? []
    const set = new Set<string>(raw)
    cfg.exempt_groups.forEach((g) => set.add(g))
    return [...set].sort().map((g) => ({ value: g, label: g }))
  }, [groupsQuery.data, cfg.exempt_groups])

  const update = useCallback((patch: Partial<VideoWatermarkConfig>) => {
    setCfg((prev) => ({ ...prev, ...patch, layout_mode: 'independent' }))
  }, [])

  // Redraw interactive 16:9 preview canvas (always independent logo & text layers)
  useEffect(() => {
    const canvas = previewCanvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    const W = canvas.width
    const H = canvas.height

    // Cinema dark gradient + subtle rule-of-thirds grid backdrop
    const grad = ctx.createLinearGradient(0, 0, W, H)
    grad.addColorStop(0, '#171c28')
    grad.addColorStop(0.5, '#242c3d')
    grad.addColorStop(1, '#12161f')
    ctx.fillStyle = grad
    ctx.fillRect(0, 0, W, H)

    ctx.strokeStyle = 'rgba(255,255,255,0.06)'
    ctx.lineWidth = 1
    for (let x = W / 3; x < W; x += W / 3) {
      ctx.beginPath()
      ctx.moveTo(x, 0)
      ctx.lineTo(x, H)
      ctx.stroke()
    }
    for (let y = H / 3; y < H; y += H / 3) {
      ctx.beginPath()
      ctx.moveTo(0, y)
      ctx.lineTo(W, y)
      ctx.stroke()
    }

    const drawStampAt = (
      stamp: HTMLCanvasElement,
      xPct: number,
      yPct: number,
      highlight: boolean
    ) => {
      const cx = (Math.max(0, Math.min(100, xPct)) / 100) * W
      const cy = (Math.max(0, Math.min(100, yPct)) / 100) * H
      let px = Math.round(cx - stamp.width / 2)
      let py = Math.round(cy - stamp.height / 2)
      px = Math.max(8, Math.min(W - stamp.width - 8, px))
      py = Math.max(8, Math.min(H - stamp.height - 8, py))
      ctx.drawImage(stamp, px, py)
      if (highlight) {
        ctx.save()
        ctx.strokeStyle = 'rgba(59, 130, 246, 0.85)'
        ctx.lineWidth = 1.5
        ctx.setLineDash([4, 3])
        ctx.strokeRect(px - 2, py - 2, stamp.width + 4, stamp.height + 4)
        ctx.restore()
      }
    }

    if (logoImg) {
      const lp = renderLogoStamp(logoImg, cfg, W)
      drawStampAt(
        lp.canvas,
        cfg.logo_x,
        cfg.logo_y,
        draggingTarget === 'logo' || activeLayer === 'logo'
      )
    }
    if (cfg.text.trim()) {
      const tp = renderTextStamp(cfg, W)
      if (tp) {
        drawStampAt(
          tp.canvas,
          cfg.text_x,
          cfg.text_y,
          draggingTarget === 'text' || activeLayer === 'text'
        )
      }
    }
  }, [cfg, logoImg, draggingTarget, activeLayer])

  const handleCanvasPointerDown = (
    e: React.PointerEvent<HTMLCanvasElement>
  ) => {
    const canvas = previewCanvasRef.current
    if (!canvas) return
    const rect = canvas.getBoundingClientRect()
    const px = Math.max(
      2,
      Math.min(98, Math.round(((e.clientX - rect.left) / rect.width) * 100))
    )
    const py = Math.max(
      2,
      Math.min(98, Math.round(((e.clientY - rect.top) / rect.height) * 100))
    )

    const hasLogo = Boolean(logoImg)
    const hasText = Boolean(cfg.text.trim())
    if (!hasLogo && !hasText) return

    let target: 'logo' | 'text'
    if (activeLayer === 'logo' && hasLogo) {
      target = 'logo'
    } else if (activeLayer === 'text' && hasText) {
      target = 'text'
    } else {
      const dLogo = hasLogo
        ? Math.hypot(px - cfg.logo_x, py - cfg.logo_y)
        : Number.POSITIVE_INFINITY
      const dText = hasText
        ? Math.hypot(px - cfg.text_x, py - cfg.text_y)
        : Number.POSITIVE_INFINITY
      target = dLogo <= dText ? 'logo' : 'text'
    }

    setDraggingTarget(target)
    if (target === 'logo') update({ logo_x: px, logo_y: py })
    else update({ text_x: px, text_y: py })
    canvas.setPointerCapture(e.pointerId)
  }

  const handleCanvasPointerMove = (
    e: React.PointerEvent<HTMLCanvasElement>
  ) => {
    if (!draggingTarget) return
    const canvas = previewCanvasRef.current
    if (!canvas) return
    const rect = canvas.getBoundingClientRect()
    const px = Math.max(
      2,
      Math.min(98, Math.round(((e.clientX - rect.left) / rect.width) * 100))
    )
    const py = Math.max(
      2,
      Math.min(98, Math.round(((e.clientY - rect.top) / rect.height) * 100))
    )
    if (draggingTarget === 'logo') update({ logo_x: px, logo_y: py })
    else update({ text_x: px, text_y: py })
  }

  const handleLogoUpload = async (file: File) => {
    // Immediately render local preview while uploading so the logo shows up instantaneously.
    const reader = new FileReader()
    reader.onload = () => {
      if (typeof reader.result === 'string') {
        setLocalLogoDataUrl(reader.result)
      }
    }
    reader.readAsDataURL(file)

    const formData = new FormData()
    formData.append('file', file)
    setUploadingLogo(true)
    try {
      const res = await api.post<{
        success: boolean
        data?: { url: string }
        message?: string
      }>('/api/admin/video/watermark/logo', formData, {
        headers: { 'Content-Type': 'multipart/form-data' },
      })
      if (res.data?.success && res.data.data?.url) {
        update({ logo_url: res.data.data.url })
        toast.success(t('Watermark logo uploaded'))
      } else {
        setLocalLogoDataUrl('')
        toast.error(
          res.data?.message ? t(res.data.message) : t('Failed to upload image')
        )
      }
    } catch {
      setLocalLogoDataUrl('')
      toast.error(t('Failed to upload image'))
    } finally {
      setUploadingLogo(false)
    }
  }

  const handleSave = useCallback(async (): Promise<boolean> => {
    if (savingRef.current || uploadingLogo) return false
    savingRef.current = true
    setSaving(true)
    try {
      const refW = 1280
      let logoPNG = ''
      let textPNG = ''
      const currentEnabled = enabledRef.current
      const nextCfg: VideoWatermarkConfig = {
        ...cfgRef.current,
        layout_mode: 'independent',
      }

      if (currentEnabled) {
        if (nextCfg.logo_url && !logoImg) throw new Error('Logo is not ready')
        if (nextCfg.logo_url && logoImg) {
          const lp = renderLogoStamp(logoImg, nextCfg, refW)
          logoPNG = lp.canvas.toDataURL('image/png')
          nextCfg.logo_width_pct = Number(lp.widthPct.toFixed(2))
        }
        if (nextCfg.text.trim()) {
          const tp = renderTextStamp(nextCfg, refW)
          if (!tp) throw new Error('Canvas is unavailable')
          textPNG = tp.canvas.toDataURL('image/png')
          nextCfg.text_width_pct = Number(tp.widthPct.toFixed(2))
        }
        nextCfg.logo_file = ''
        nextCfg.text_file = ''
        nextCfg.combined_file = ''
        if (logoPNG || textPNG) {
          const rendered = await api.post<{
            success: boolean
            data?: {
              logo_file?: string
              text_file?: string
              combined_file?: string
            }
          }>('/api/admin/video/watermark/render', {
            combined_png: '',
            logo_png: logoPNG,
            text_png: textPNG,
          })
          if (
            !rendered.data.success ||
            !rendered.data.data ||
            (logoPNG && !rendered.data.data.logo_file) ||
            (textPNG && !rendered.data.data.text_file)
          ) {
            throw new Error('Watermark render failed')
          }
          nextCfg.logo_file = rendered.data.data.logo_file ?? ''
          nextCfg.text_file = rendered.data.data.text_file ?? ''
          nextCfg.combined_file = rendered.data.data.combined_file ?? ''
        }
      } else {
        // Disabled designs keep their sources for re-enabling, but removing a
        // layer must also release its rendered reference after the save commits.
        if (!nextCfg.logo_url) nextCfg.logo_file = ''
        if (!nextCfg.text.trim()) nextCfg.text_file = ''
        if (!nextCfg.logo_url && !nextCfg.text.trim()) {
          nextCfg.combined_file = ''
        }
      }

      await updateOptions.mutateAsync({
        'video_storage_setting.watermark_enabled': currentEnabled,
        'video_storage_setting.watermark_config': JSON.stringify(nextCfg),
      })
      setCfg(nextCfg)
      cfgRef.current = nextCfg
      toast.success(t('Video watermark settings saved'))
      return true
    } catch {
      toast.error(t('Failed to save video watermark settings'))
      return false
    } finally {
      setSaving(false)
      window.setTimeout(() => {
        savingRef.current = false
      }, 300)
    }
  }, [logoImg, t, updateOptions, uploadingLogo])

  useEffect(() => {
    if (!onRegisterSave) return
    onRegisterSave(handleSave)
    return () => onRegisterSave(null)
  }, [handleSave, onRegisterSave])

  return (
    <SettingsSection
      title={t('Video Watermark Studio')}
      description={t(
        'Optionally stamp a custom logo and/or multi-line text watermark onto all generated Studio and Playground videos.'
      )}
      actions={
        <div className='flex flex-wrap items-center gap-2'>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={saving || uploadingLogo}
            onClick={() => {
              setCfg({ ...DEFAULT_WATERMARK_CONFIG })
              setEnabled(false)
              setLogoImg(null)
              setLocalLogoDataUrl('')
              setActiveLayer('auto')
              toast.success(t('Watermark settings reset to defaults'))
            }}
          >
            <RotateCcw className='mr-1.5 size-4' />
            {t('Reset all to defaults')}
          </Button>
          <Button
            type='button'
            size='sm'
            disabled={saving || uploadingLogo}
            onClick={() => void handleSave()}
          >
            {saving ? (
              <Loader2 className='mr-1.5 size-4 animate-spin' />
            ) : (
              <Save className='mr-1.5 size-4' />
            )}
            {t('Save Watermark')}
          </Button>
        </div>
      }
    >
      <div className='space-y-6'>
        <div className='bg-card flex items-center justify-between gap-4 rounded-xl border p-4 shadow-2xs'>
          <div className='space-y-0.5'>
            <Label className='text-sm font-semibold'>
              {t('Enable Video Watermark')}
            </Label>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Automatically burns the designed watermark onto generated videos unless the model or user group is exempt.'
              )}
            </p>
          </div>
          <Switch checked={enabled} onCheckedChange={setEnabled} />
        </div>

        {enabled && (
          <div className='grid gap-5 lg:grid-cols-12 lg:items-start'>
            {/* RIGHT: Sticky Interactive 16:9 Video Preview */}
            <div className='bg-card space-y-3 rounded-xl border p-4 shadow-2xs lg:sticky lg:top-4 lg:order-2 lg:col-span-6'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='flex items-center gap-2'>
                  <IconBadge tone='primary' size='sm'>
                    <Sparkles />
                  </IconBadge>
                  <div>
                    <h3 className='text-sm font-semibold'>
                      {t('Live Watermark Preview (16:9)')}
                    </h3>
                    <p className='text-muted-foreground flex items-center gap-1 text-xs'>
                      <Move className='size-3' />
                      {t(
                        'Logo and text move independently — drag either element directly on the canvas.'
                      )}
                    </p>
                  </div>
                </div>

                {/* Drag target selector for precision when layers are close */}
                <div className='bg-muted/60 inline-flex items-center gap-1 rounded-lg border p-1 text-xs'>
                  <Button
                    type='button'
                    size='sm'
                    variant={activeLayer === 'auto' ? 'secondary' : 'ghost'}
                    className='h-7 px-2.5 text-xs'
                    onClick={() => setActiveLayer('auto')}
                  >
                    {t('Auto')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant={activeLayer === 'logo' ? 'secondary' : 'ghost'}
                    className='h-7 px-2.5 text-xs'
                    onClick={() => setActiveLayer('logo')}
                    disabled={!logoImg}
                  >
                    {t('Logo')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant={activeLayer === 'text' ? 'secondary' : 'ghost'}
                    className='h-7 px-2.5 text-xs'
                    onClick={() => setActiveLayer('text')}
                    disabled={!cfg.text.trim()}
                  >
                    {t('Text')}
                  </Button>
                </div>
              </div>

              <div className='overflow-hidden rounded-xl border bg-slate-950 shadow-sm'>
                <canvas
                  ref={previewCanvasRef}
                  width={640}
                  height={360}
                  onPointerDown={handleCanvasPointerDown}
                  onPointerMove={handleCanvasPointerMove}
                  onPointerUp={() => setDraggingTarget(null)}
                  onPointerCancel={() => setDraggingTarget(null)}
                  className='aspect-video w-full cursor-grab touch-none active:cursor-grabbing'
                />
              </div>
            </div>

            {/* LEFT: Clean Non-Scrolling Settings Panel (Logo / Text / Exemptions) */}
            <div className='space-y-3 lg:order-1 lg:col-span-6'>
              <div className='bg-muted/60 grid grid-cols-3 gap-1 rounded-xl border p-1'>
                <Button
                  type='button'
                  size='sm'
                  variant={editorTab === 'logo' ? 'secondary' : 'ghost'}
                  className='h-8 text-xs font-medium'
                  onClick={() => setEditorTab('logo')}
                >
                  {t('Logo Watermark')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant={editorTab === 'text' ? 'secondary' : 'ghost'}
                  className='h-8 text-xs font-medium'
                  onClick={() => setEditorTab('text')}
                >
                  {t('Text Watermark')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant={editorTab === 'exempt' ? 'secondary' : 'ghost'}
                  className='h-8 text-xs font-medium'
                  onClick={() => setEditorTab('exempt')}
                >
                  {t('Watermark Exemptions')}
                </Button>
              </div>

              {/* Logo Card */}
              <div
                className={
                  editorTab === 'logo'
                    ? 'bg-card space-y-4 rounded-xl border p-4 shadow-2xs'
                    : 'hidden'
                }
              >
                <div className='flex flex-wrap items-center justify-between gap-2 border-b pb-3'>
                  <div className='flex items-center gap-2.5'>
                    <IconBadge tone='info' size='sm'>
                      <ImageIcon />
                    </IconBadge>
                    <div>
                      <Label className='text-sm font-semibold'>
                        {t('Logo Watermark')}
                      </Label>
                      <div className='text-muted-foreground font-mono text-[11px]'>
                        X: {cfg.logo_x}% · Y: {cfg.logo_y}%
                      </div>
                    </div>
                  </div>
                  <div className='flex items-center gap-1.5'>
                    <input
                      ref={fileInputRef}
                      type='file'
                      accept='image/png,image/jpeg,image/webp,image/gif'
                      className='hidden'
                      onChange={(e) => {
                        const f = e.target.files?.[0]
                        if (f) void handleLogoUpload(f)
                        e.target.value = ''
                      }}
                    />
                    <Button
                      type='button'
                      size='sm'
                      variant='outline'
                      disabled={uploadingLogo}
                      onClick={() => fileInputRef.current?.click()}
                    >
                      {uploadingLogo ? (
                        <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                      ) : (
                        <ImagePlus className='mr-1.5 size-3.5' />
                      )}
                      {t('Upload Logo')}
                    </Button>
                    {(cfg.logo_url || localLogoDataUrl) && (
                      <Button
                        type='button'
                        size='icon'
                        variant='ghost'
                        className='text-destructive hover:text-destructive size-8'
                        onClick={() => {
                          setLocalLogoDataUrl('')
                          setLogoImg(null)
                          update({ logo_url: '' })
                        }}
                        aria-label={t('Remove Logo')}
                      >
                        <Trash2 className='size-4' />
                      </Button>
                    )}
                  </div>
                </div>

                <div className='flex items-center justify-between'>
                  <Label className='text-xs'>
                    {t('Remove colors (Black & White)')}
                  </Label>
                  <Switch
                    checked={cfg.logo_grayscale}
                    onCheckedChange={(checked) =>
                      update({ logo_grayscale: checked })
                    }
                  />
                </div>

                <div className='space-y-1.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span>{t('Logo Size')}</span>
                    <Badge
                      variant='secondary'
                      className='font-mono text-[11px]'
                    >
                      {cfg.logo_scale}%
                    </Badge>
                  </div>
                  <input
                    type='range'
                    min={1}
                    max={45}
                    step={0.5}
                    value={cfg.logo_scale}
                    onChange={(e) =>
                      update({ logo_scale: Number(e.target.value) })
                    }
                    className='accent-primary w-full'
                  />
                </div>

                <div className='space-y-1.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span>{t('Logo Opacity')}</span>
                    <Badge
                      variant='secondary'
                      className='font-mono text-[11px]'
                    >
                      {Math.round(cfg.logo_opacity * 100)}%
                    </Badge>
                  </div>
                  <input
                    type='range'
                    min={5}
                    max={100}
                    step={1}
                    value={Math.round(cfg.logo_opacity * 100)}
                    onChange={(e) =>
                      update({ logo_opacity: Number(e.target.value) / 100 })
                    }
                    className='accent-primary w-full'
                  />
                </div>

                <div className='space-y-1.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span className='flex items-center gap-1'>
                      <RotateCw className='size-3' />
                      {t('Logo Rotation')}
                    </span>
                    <Badge
                      variant='secondary'
                      className='font-mono text-[11px]'
                    >
                      {cfg.logo_rotation}°
                    </Badge>
                  </div>
                  <input
                    type='range'
                    min={-180}
                    max={180}
                    step={1}
                    value={cfg.logo_rotation}
                    onChange={(e) =>
                      update({ logo_rotation: Number(e.target.value) })
                    }
                    className='accent-primary w-full'
                  />
                </div>

                <div className='space-y-2 border-t pt-3'>
                  <Label className='text-muted-foreground text-xs'>
                    {t('Quick Position')}
                  </Label>
                  <div className='flex flex-wrap gap-1.5'>
                    {PRESETS.map((p) => (
                      <Button
                        key={`logo-${p.id}`}
                        type='button'
                        size='sm'
                        variant={
                          Math.abs(cfg.logo_x - p.x) <= 5 &&
                          Math.abs(cfg.logo_y - p.y) <= 5
                            ? 'secondary'
                            : 'outline'
                        }
                        className='h-7 px-2.5 text-xs'
                        onClick={() => update({ logo_x: p.x, logo_y: p.y })}
                      >
                        {t(p.label)}
                      </Button>
                    ))}
                  </div>
                  <div className='grid grid-cols-2 gap-3 pt-1'>
                    <div className='space-y-1'>
                      <div className='flex justify-between text-xs'>
                        <span>X</span>
                        <span className='font-mono'>{cfg.logo_x}%</span>
                      </div>
                      <input
                        type='range'
                        min={0}
                        max={100}
                        value={cfg.logo_x}
                        onChange={(e) =>
                          update({ logo_x: Number(e.target.value) })
                        }
                        className='accent-primary w-full'
                      />
                    </div>
                    <div className='space-y-1'>
                      <div className='flex justify-between text-xs'>
                        <span>Y</span>
                        <span className='font-mono'>{cfg.logo_y}%</span>
                      </div>
                      <input
                        type='range'
                        min={0}
                        max={100}
                        value={cfg.logo_y}
                        onChange={(e) =>
                          update({ logo_y: Number(e.target.value) })
                        }
                        className='accent-primary w-full'
                      />
                    </div>
                  </div>
                </div>
              </div>

              {/* Text Card */}
              <div
                className={
                  editorTab === 'text'
                    ? 'bg-card space-y-4 rounded-xl border p-4 shadow-2xs'
                    : 'hidden'
                }
              >
                <div className='flex items-center gap-2.5 border-b pb-3'>
                  <IconBadge tone='chart-4' size='sm'>
                    <Type />
                  </IconBadge>
                  <div>
                    <Label className='text-sm font-semibold'>
                      {t('Text Watermark')}
                    </Label>
                    <div className='text-muted-foreground font-mono text-[11px]'>
                      X: {cfg.text_x}% · Y: {cfg.text_y}%
                    </div>
                  </div>
                </div>

                <div className='space-y-1.5'>
                  <Textarea
                    rows={3}
                    value={cfg.text}
                    onChange={(e) => update({ text: e.target.value })}
                    placeholder={t(
                      'Enter single or multi-line watermark text...'
                    )}
                    className='text-xs'
                  />
                </div>

                <div className='flex flex-wrap items-center justify-between gap-3'>
                  <div className='flex items-center gap-2'>
                    <Label className='text-xs'>{t('Black & White Text')}</Label>
                    <Switch
                      checked={cfg.text_grayscale}
                      onCheckedChange={(checked) =>
                        update({ text_grayscale: checked })
                      }
                    />
                  </div>
                  {cfg.text_grayscale ? (
                    <div className='flex items-center gap-1'>
                      <Button
                        type='button'
                        size='sm'
                        variant={
                          cfg.text_mono_shade === 'white'
                            ? 'secondary'
                            : 'outline'
                        }
                        className='h-7 px-2.5 text-xs'
                        onClick={() => update({ text_mono_shade: 'white' })}
                      >
                        {t('White')}
                      </Button>
                      <Button
                        type='button'
                        size='sm'
                        variant={
                          cfg.text_mono_shade === 'black'
                            ? 'secondary'
                            : 'outline'
                        }
                        className='h-7 px-2.5 text-xs'
                        onClick={() => update({ text_mono_shade: 'black' })}
                      >
                        {t('Black')}
                      </Button>
                    </div>
                  ) : (
                    <div className='flex items-center gap-2'>
                      <Label className='text-xs'>{t('Color')}</Label>
                      <Input
                        type='color'
                        value={cfg.text_color}
                        onChange={(e) => update({ text_color: e.target.value })}
                        className='h-7 w-12 cursor-pointer p-0.5'
                      />
                    </div>
                  )}
                </div>

                <div className='flex items-center justify-between'>
                  <Label className='text-xs'>{t('Drop Shadow')}</Label>
                  <Switch
                    checked={cfg.text_shadow}
                    onCheckedChange={(checked) =>
                      update({ text_shadow: checked })
                    }
                  />
                </div>

                <div className='space-y-1.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span>{t('Font Size')}</span>
                    <Badge
                      variant='secondary'
                      className='font-mono text-[11px]'
                    >
                      {cfg.text_font_size}px
                    </Badge>
                  </div>
                  <input
                    type='range'
                    min={10}
                    max={64}
                    step={1}
                    value={cfg.text_font_size}
                    onChange={(e) =>
                      update({ text_font_size: Number(e.target.value) })
                    }
                    className='accent-primary w-full'
                  />
                </div>

                <div className='space-y-1.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span>{t('Text Opacity')}</span>
                    <Badge
                      variant='secondary'
                      className='font-mono text-[11px]'
                    >
                      {Math.round(cfg.text_opacity * 100)}%
                    </Badge>
                  </div>
                  <input
                    type='range'
                    min={5}
                    max={100}
                    step={1}
                    value={Math.round(cfg.text_opacity * 100)}
                    onChange={(e) =>
                      update({ text_opacity: Number(e.target.value) / 100 })
                    }
                    className='accent-primary w-full'
                  />
                </div>

                <div className='space-y-1.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span className='flex items-center gap-1'>
                      <RotateCw className='size-3' />
                      {t('Text Rotation')}
                    </span>
                    <Badge
                      variant='secondary'
                      className='font-mono text-[11px]'
                    >
                      {cfg.text_rotation}°
                    </Badge>
                  </div>
                  <input
                    type='range'
                    min={-180}
                    max={180}
                    step={1}
                    value={cfg.text_rotation}
                    onChange={(e) =>
                      update({ text_rotation: Number(e.target.value) })
                    }
                    className='accent-primary w-full'
                  />
                </div>

                <div className='space-y-2 border-t pt-3'>
                  <Label className='text-muted-foreground text-xs'>
                    {t('Quick Position')}
                  </Label>
                  <div className='flex flex-wrap gap-1.5'>
                    {PRESETS.map((p) => (
                      <Button
                        key={`text-${p.id}`}
                        type='button'
                        size='sm'
                        variant={
                          Math.abs(cfg.text_x - p.x) <= 5 &&
                          Math.abs(cfg.text_y - p.y) <= 5
                            ? 'secondary'
                            : 'outline'
                        }
                        className='h-7 px-2.5 text-xs'
                        onClick={() => update({ text_x: p.x, text_y: p.y })}
                      >
                        {t(p.label)}
                      </Button>
                    ))}
                  </div>
                  <div className='grid grid-cols-2 gap-3 pt-1'>
                    <div className='space-y-1'>
                      <div className='flex justify-between text-xs'>
                        <span>X</span>
                        <span className='font-mono'>{cfg.text_x}%</span>
                      </div>
                      <input
                        type='range'
                        min={0}
                        max={100}
                        value={cfg.text_x}
                        onChange={(e) =>
                          update({ text_x: Number(e.target.value) })
                        }
                        className='accent-primary w-full'
                      />
                    </div>
                    <div className='space-y-1'>
                      <div className='flex justify-between text-xs'>
                        <span>Y</span>
                        <span className='font-mono'>{cfg.text_y}%</span>
                      </div>
                      <input
                        type='range'
                        min={0}
                        max={100}
                        value={cfg.text_y}
                        onChange={(e) =>
                          update({ text_y: Number(e.target.value) })
                        }
                        className='accent-primary w-full'
                      />
                    </div>
                  </div>
                </div>
              </div>

              {/* Exemption Selectors */}
              <div
                className={
                  editorTab === 'exempt'
                    ? 'bg-card space-y-4 rounded-xl border p-4 shadow-2xs'
                    : 'hidden'
                }
              >
                <div className='flex items-center gap-2.5 border-b pb-3'>
                  <IconBadge tone='success' size='sm'>
                    <ShieldCheck />
                  </IconBadge>
                  <div>
                    <h3 className='text-sm font-semibold'>
                      {t('Watermark Exemptions')}
                    </h3>
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'Skip watermarking for specific models, user groups, or users.'
                      )}
                    </p>
                  </div>
                </div>
                <div className='grid gap-4 sm:grid-cols-1'>
                  <div className='space-y-1.5'>
                    <Label htmlFor='watermark-exempt-models'>
                      {t('Watermark-Free Models')}
                    </Label>
                    <MultiSelect
                      id='watermark-exempt-models'
                      aria-label={t('Watermark-Free Models')}
                      aria-describedby='watermark-exempt-models-help'
                      className='min-h-10 py-1.5'
                      emptyText={modelEmptyText}
                      options={modelOptions}
                      selected={cfg.exempt_models}
                      onChange={(exempt_models) => update({ exempt_models })}
                      placeholder={t(
                        'Select models exempt from watermarking...'
                      )}
                    />
                    <p
                      id='watermark-exempt-models-help'
                      className='text-muted-foreground text-xs'
                    >
                      {t(
                        'Videos generated with these models will not include a watermark.'
                      )}
                    </p>
                  </div>
                  <div className='space-y-1.5'>
                    <Label htmlFor='watermark-exempt-groups'>
                      {t('Watermark-Free User Groups')}
                    </Label>
                    <MultiSelect
                      id='watermark-exempt-groups'
                      aria-label={t('Watermark-Free User Groups')}
                      aria-describedby='watermark-exempt-groups-help'
                      className='min-h-10 py-1.5'
                      emptyText={groupEmptyText}
                      options={groupOptions}
                      selected={cfg.exempt_groups}
                      onChange={(exempt_groups) => update({ exempt_groups })}
                      placeholder={t(
                        'Select user groups exempt from watermarking...'
                      )}
                    />
                    <p
                      id='watermark-exempt-groups-help'
                      className='text-muted-foreground text-xs'
                    >
                      {t(
                        'Users in these groups will receive clean videos without any watermark.'
                      )}
                    </p>
                  </div>
                  <div className='space-y-1.5'>
                    <Label htmlFor='watermark-exempt-users'>
                      {t('Watermark-Free Users')}
                    </Label>
                    <SettingsUserSelect
                      id='watermark-exempt-users'
                      aria-label={t('Watermark-Free Users')}
                      aria-describedby='watermark-exempt-users-help'
                      className='min-h-10 py-1.5'
                      selected={cfg.exempt_users}
                      onChange={(exempt_users) => update({ exempt_users })}
                    />
                    <p
                      id='watermark-exempt-users-help'
                      className='text-muted-foreground text-xs'
                    >
                      {t(
                        'These users will receive videos without a watermark.'
                      )}
                    </p>
                  </div>
                </div>
              </div>
            </div>
          </div>
        )}
      </div>
    </SettingsSection>
  )
}
