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
  ImagePlus,
  Loader2,
  Move,
  RotateCcw,
  RotateCw,
  Sparkles,
  Trash2,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { getAllModels } from '@/features/channels/api'
import { api } from '@/lib/api'

import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

export interface VideoWatermarkConfig {
  logo_url: string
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
  layout_mode: 'right' | 'left' | 'below' | 'above' | 'independent'
  group_x: number
  group_y: number
  group_scale: number
  stamp_width_pct?: number
  logo_width_pct?: number
  text_width_pct?: number
  exempt_models: string[]
  exempt_groups: string[]
}

const DEFAULT_WATERMARK_CONFIG: VideoWatermarkConfig = {
  logo_url: '',
  logo_grayscale: false,
  logo_opacity: 0.85,
  logo_scale: 14,
  logo_rotation: 0,
  logo_x: 16,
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
  // Independent by default: the logo and the text each keep their own anchor,
  // so dragging one never moves the other.
  layout_mode: 'independent',
  group_x: 84,
  group_y: 86,
  group_scale: 26,
  exempt_models: [],
  exempt_groups: [],
}

function parseWatermarkConfig(raw?: string): VideoWatermarkConfig {
  if (!raw || !raw.trim()) return { ...DEFAULT_WATERMARK_CONFIG }
  try {
    const parsed = JSON.parse(raw) as Partial<VideoWatermarkConfig>
    return {
      ...DEFAULT_WATERMARK_CONFIG,
      ...parsed,
      exempt_models: Array.isArray(parsed.exempt_models) ? parsed.exempt_models : [],
      exempt_groups: Array.isArray(parsed.exempt_groups) ? parsed.exempt_groups : [],
    }
  } catch {
    return { ...DEFAULT_WATERMARK_CONFIG }
  }
}

function convertImageToGrayscaleCanvas(img: HTMLImageElement): HTMLCanvasElement {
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
  const baseW = Math.max(32, Math.round(refCanvasW * (cfg.logo_scale / 100)))
  const aspect =
    logoImg.naturalWidth > 0 && logoImg.naturalHeight > 0
      ? logoImg.naturalWidth / logoImg.naturalHeight
      : 1
  const baseH = Math.max(24, Math.round(baseW / aspect))
  const rad = (cfg.logo_rotation * Math.PI) / 180
  const cos = Math.abs(Math.cos(rad))
  const sin = Math.abs(Math.sin(rad))
  const pad = 16
  const outW = Math.ceil(baseW * cos + baseH * sin) + pad * 2
  const outH = Math.ceil(baseW * sin + baseH * cos) + pad * 2

  const c = document.createElement('canvas')
  c.width = Math.max(4, outW)
  c.height = Math.max(4, outH)
  const ctx = c.getContext('2d')!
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
  const fontSize = Math.max(12, Math.round(cfg.text_font_size * scaleFactor))
  const tmp = document.createElement('canvas')
  const tmpCtx = tmp.getContext('2d')!
  const metrics = measureTextBlock(tmpCtx, cfg.text, fontSize)

  const rad = (cfg.text_rotation * Math.PI) / 180
  const cos = Math.abs(Math.cos(rad))
  const sin = Math.abs(Math.sin(rad))
  const pad = Math.ceil(fontSize * 0.6)
  const outW = Math.ceil(metrics.width * cos + metrics.height * sin) + pad * 2
  const outH = Math.ceil(metrics.width * sin + metrics.height * cos) + pad * 2

  const c = document.createElement('canvas')
  c.width = Math.max(4, outW)
  c.height = Math.max(4, outH)
  const ctx = c.getContext('2d')!
  ctx.save()
  ctx.globalAlpha = Math.max(0.05, Math.min(1, cfg.text_opacity))
  ctx.translate(c.width / 2, c.height / 2)
  ctx.rotate(rad)
  ctx.font = `700 ${fontSize}px "Inter", "Segoe UI", system-ui, sans-serif`
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  const fillColor = cfg.text_grayscale
    ? cfg.text_mono_shade === 'black'
      ? '#111111'
      : '#ffffff'
    : cfg.text_color || '#ffffff'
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

function renderCombinedStamp(
  logoImg: HTMLImageElement | null,
  cfg: VideoWatermarkConfig,
  refCanvasW: number
): { canvas: HTMLCanvasElement; widthPct: number } | null {
  const logoPart = logoImg ? renderLogoStamp(logoImg, cfg, refCanvasW) : null
  const textPart = cfg.text.trim() ? renderTextStamp(cfg, refCanvasW) : null
  if (!logoPart && !textPart) return null
  if (logoPart && !textPart) return logoPart
  if (!logoPart && textPart) return textPart

  const gap = Math.round(refCanvasW * 0.014)
  const lc = logoPart!.canvas
  const tc = textPart!.canvas
  const isHorizontal = cfg.layout_mode === 'right' || cfg.layout_mode === 'left'
  const outW = isHorizontal
    ? lc.width + gap + tc.width
    : Math.max(lc.width, tc.width)
  const outH = isHorizontal
    ? Math.max(lc.height, tc.height)
    : lc.height + gap + tc.height

  const c = document.createElement('canvas')
  c.width = Math.max(4, outW)
  c.height = Math.max(4, outH)
  const ctx = c.getContext('2d')!

  if (cfg.layout_mode === 'right') {
    ctx.drawImage(lc, 0, (outH - lc.height) / 2)
    ctx.drawImage(tc, lc.width + gap, (outH - tc.height) / 2)
  } else if (cfg.layout_mode === 'left') {
    ctx.drawImage(tc, 0, (outH - tc.height) / 2)
    ctx.drawImage(lc, tc.width + gap, (outH - lc.height) / 2)
  } else if (cfg.layout_mode === 'above') {
    ctx.drawImage(tc, (outW - tc.width) / 2, 0)
    ctx.drawImage(lc, (outW - lc.width) / 2, tc.height + gap)
  } else {
    // below
    ctx.drawImage(lc, (outW - lc.width) / 2, 0)
    ctx.drawImage(tc, (outW - tc.width) / 2, lc.height + gap)
  }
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
  /**
   * Lets the surrounding settings page own the only Save button. The designer
   * registers its save routine so one page-level Save persists both the video
   * storage settings and the watermark design.
   */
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
  const [logoImg, setLogoImg] = useState<HTMLImageElement | null>(null)
  const [uploadingLogo, setUploadingLogo] = useState(false)
  const [saving, setSaving] = useState(false)
  const [draggingTarget, setDraggingTarget] = useState<
    null | 'group' | 'logo' | 'text'
  >(null)

  useEffect(() => {
    setEnabled(defaultEnabled)
  }, [defaultEnabled])

  useEffect(() => {
    setCfg(parseWatermarkConfig(defaultConfigRaw))
  }, [defaultConfigRaw])

  useEffect(() => {
    if (!cfg.logo_url) {
      setLogoImg(null)
      return
    }
    let cancelled = false
    const img = new Image()
    img.crossOrigin = 'anonymous'
    img.onload = () => {
      if (!cancelled) setLogoImg(img)
    }
    img.onerror = () => {
      if (!cancelled) setLogoImg(null)
    }
    img.src = cfg.logo_url
    return () => {
      cancelled = true
    }
  }, [cfg.logo_url])

  const modelsQuery = useQuery({
    queryKey: ['all-models-watermark-exempt'],
    queryFn: getAllModels,
    staleTime: 60_000,
  })
  const groupsQuery = useQuery({
    queryKey: ['admin-group-list'],
    queryFn: async () => {
      const res = await api.get<{ success: boolean; data?: string[] }>('/api/group/')
      return Array.isArray(res.data?.data) ? res.data.data : []
    },
    staleTime: 60_000,
  })

  const modelOptions = useMemo(() => {
    const rawItems = modelsQuery.data?.data ?? []
    const set = new Set<string>()
    for (const item of rawItems) {
      if (item && typeof item.id === 'string' && item.id.trim()) {
        set.add(item.id.trim())
      }
    }
    cfg.exempt_models.forEach((m) => set.add(m))
    return [...set].sort().map((m) => ({ value: m, label: m }))
  }, [modelsQuery.data, cfg.exempt_models])

  const groupOptions = useMemo(() => {
    const raw = groupsQuery.data ?? []
    const set = new Set<string>(raw)
    cfg.exempt_groups.forEach((g) => set.add(g))
    return [...set].sort().map((g) => ({ value: g, label: g }))
  }, [groupsQuery.data, cfg.exempt_groups])

  const update = useCallback((patch: Partial<VideoWatermarkConfig>) => {
    setCfg((prev) => ({ ...prev, ...patch }))
  }, [])

  // Redraw interactive 16:9 preview canvas
  useEffect(() => {
    const canvas = previewCanvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    const W = canvas.width
    const H = canvas.height

    // Cinema dark gradient + subtle grid backdrop so both white & black watermarks stay readable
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

    const drawStampAt = (stamp: HTMLCanvasElement, xPct: number, yPct: number) => {
      const cx = (Math.max(0, Math.min(100, xPct)) / 100) * W
      const cy = (Math.max(0, Math.min(100, yPct)) / 100) * H
      let px = Math.round(cx - stamp.width / 2)
      let py = Math.round(cy - stamp.height / 2)
      px = Math.max(8, Math.min(W - stamp.width - 8, px))
      py = Math.max(8, Math.min(H - stamp.height - 8, py))
      ctx.drawImage(stamp, px, py)
    }

    if (cfg.layout_mode === 'independent') {
      if (logoImg) {
        const lp = renderLogoStamp(logoImg, cfg, W)
        drawStampAt(lp.canvas, cfg.logo_x, cfg.logo_y)
      }
      if (cfg.text.trim()) {
        const tp = renderTextStamp(cfg, W)
        if (tp) drawStampAt(tp.canvas, cfg.text_x, cfg.text_y)
      }
    } else {
      const combined = renderCombinedStamp(logoImg, cfg, W)
      if (combined) {
        drawStampAt(combined.canvas, cfg.group_x, cfg.group_y)
      }
    }
  }, [cfg, logoImg])

  const dragOffsetRef = useRef({ x: 0, y: 0 })

  // Where a stamp actually lands on the preview, mirroring drawStampAt's edge
  // clamping so pointer hit-testing matches what the user sees.
  const stampRect = useCallback(
    (stamp: HTMLCanvasElement, xPct: number, yPct: number, W: number, H: number) => {
      const cx = (Math.max(0, Math.min(100, xPct)) / 100) * W
      const cy = (Math.max(0, Math.min(100, yPct)) / 100) * H
      const x = Math.max(8, Math.min(W - stamp.width - 8, Math.round(cx - stamp.width / 2)))
      const y = Math.max(8, Math.min(H - stamp.height - 8, Math.round(cy - stamp.height / 2)))
      return { x, y, w: stamp.width, h: stamp.height }
    },
    []
  )

  const handleCanvasPointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const canvas = previewCanvasRef.current
    if (!canvas) return
    const rect = canvas.getBoundingClientRect()
    const px = ((e.clientX - rect.left) / rect.width) * 100
    const py = ((e.clientY - rect.top) / rect.height) * 100
    const W = canvas.width
    const H = canvas.height
    const canvasX = (px / 100) * W
    const canvasY = (py / 100) * H

    const hit = (
      stamp: HTMLCanvasElement | null,
      xPct: number,
      yPct: number
    ): boolean => {
      if (!stamp) return false
      const r = stampRect(stamp, xPct, yPct, W, H)
      const pad = 10
      return (
        canvasX >= r.x - pad &&
        canvasX <= r.x + r.w + pad &&
        canvasY >= r.y - pad &&
        canvasY <= r.y + r.h + pad
      )
    }

    if (cfg.layout_mode === 'independent') {
      const logoStamp = logoImg ? renderLogoStamp(logoImg, cfg, W).canvas : null
      const textStamp = cfg.text.trim() ? (renderTextStamp(cfg, W)?.canvas ?? null) : null
      let target: 'logo' | 'text' | null = null
      if (hit(logoStamp, cfg.logo_x, cfg.logo_y)) target = 'logo'
      else if (hit(textStamp, cfg.text_x, cfg.text_y)) target = 'text'
      else {
        // Clicking empty canvas does nothing instead of teleporting a stamp.
        return
      }
      const center = target === 'logo' ? cfg.logo_x : cfg.text_x
      const centerY = target === 'logo' ? cfg.logo_y : cfg.text_y
      dragOffsetRef.current = { x: center - px, y: centerY - py }
      setDraggingTarget(target)
    } else {
      dragOffsetRef.current = { x: cfg.group_x - px, y: cfg.group_y - py }
      setDraggingTarget('group')
    }
    canvas.setPointerCapture(e.pointerId)
  }

  const handleCanvasPointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!draggingTarget) return
    const canvas = previewCanvasRef.current
    if (!canvas) return
    const rect = canvas.getBoundingClientRect()
    const px = Math.max(
      0,
      Math.min(100, Math.round(((e.clientX - rect.left) / rect.width) * 100 + dragOffsetRef.current.x))
    )
    const py = Math.max(
      0,
      Math.min(100, Math.round(((e.clientY - rect.top) / rect.height) * 100 + dragOffsetRef.current.y))
    )
    if (draggingTarget === 'group') update({ group_x: px, group_y: py })
    else if (draggingTarget === 'logo') update({ logo_x: px, logo_y: py })
    else update({ text_x: px, text_y: py })
  }

  const handleLogoUpload = async (file: File) => {
    const formData = new FormData()
    formData.append('file', file)
    setUploadingLogo(true)
    try {
      const res = await api.post<{ success: boolean; data?: { url: string }; message?: string }>(
        '/api/admin/video/watermark/logo',
        formData,
        { headers: { 'Content-Type': 'multipart/form-data' } }
      )
      if (res.data?.success && res.data.data?.url) {
        update({ logo_url: res.data.data.url })
        toast.success(t('Watermark logo uploaded'))
      } else {
        toast.error(res.data?.message || t('Failed to upload image'))
      }
    } catch {
      toast.error(t('Failed to upload image'))
    } finally {
      setUploadingLogo(false)
    }
  }

  const saveWatermark = useCallback(async (): Promise<boolean> => {
    setSaving(true)
    try {
      const refW = 1280
      let combinedPNG = ''
      let logoPNG = ''
      let textPNG = ''
      // The text black & white toggle is gone; keep old configs from silently
      // rendering a monochrome watermark after the next save.
      const nextCfg: VideoWatermarkConfig = { ...cfg, text_grayscale: false }

      if (enabled) {
        if (cfg.layout_mode === 'independent') {
          if (logoImg) {
            const lp = renderLogoStamp(logoImg, cfg, refW)
            logoPNG = lp.canvas.toDataURL('image/png')
            nextCfg.logo_width_pct = Number(lp.widthPct.toFixed(2))
          }
          if (cfg.text.trim()) {
            const tp = renderTextStamp(cfg, refW)
            if (tp) {
              textPNG = tp.canvas.toDataURL('image/png')
              nextCfg.text_width_pct = Number(tp.widthPct.toFixed(2))
            }
          }
        } else {
          const combined = renderCombinedStamp(logoImg, cfg, refW)
          if (combined) {
            combinedPNG = combined.canvas.toDataURL('image/png')
            nextCfg.stamp_width_pct = Number(combined.widthPct.toFixed(2))
          }
        }

        await api.post('/api/admin/video/watermark/render', {
          combined_png: combinedPNG,
          logo_png: logoPNG,
          text_png: textPNG,
        })
      }

      await updateOptions.mutateAsync({
        'video_storage_setting.watermark_enabled': enabled,
        'video_storage_setting.watermark_config': JSON.stringify(nextCfg),
      })
      setCfg(nextCfg)
      return true
    } catch {
      return false
    } finally {
      setSaving(false)
    }
  }, [cfg, enabled, logoImg, updateOptions])

  // Hand the page-level Save button the current save routine. A ref keeps the
  // parent from re-rendering on every slider move.
  useEffect(() => {
    onRegisterSave?.(saveWatermark)
    return () => onRegisterSave?.(null)
  }, [onRegisterSave, saveWatermark])

  const layoutLabels: Record<VideoWatermarkConfig['layout_mode'], string> = {
    right: t('Text right of logo'),
    left: t('Text left of logo'),
    below: t('Text below logo'),
    above: t('Text above logo'),
    independent: t('Independent positions'),
  }

  return (
    <SettingsSection
      title={t('Video Watermark Studio')}
      description={t(
        'Optionally stamp a custom logo and/or multi-line text watermark onto all generated Studio and Playground videos.'
      )}
      actions={
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={saving}
          onClick={() => {
            setCfg({ ...DEFAULT_WATERMARK_CONFIG })
            setEnabled(false)
            setLogoImg(null)
            toast.success(t('Watermark settings reset to defaults'))
          }}
        >
          <RotateCcw className='mr-1.5 size-4' />
          {t('Reset all to defaults')}
        </Button>
      }
    >
      <div className='space-y-5'>
        <div className='flex items-center justify-between gap-4 border-b pb-4'>
          <div className='space-y-0.5'>
            <Label className='text-sm font-medium'>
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
          <div className='grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(320px,400px)] lg:items-start'>
            {/* Interactive 16:9 Live Preview Canvas — fixed while the controls scroll */}
            <div className='order-1 space-y-2 lg:sticky lg:top-16 lg:order-2 lg:col-start-2 lg:row-start-1 lg:self-start'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <Label className='flex items-center gap-1.5 text-sm font-medium'>
                  <Sparkles className='size-4 text-primary' />
                  {t('Live Watermark Preview (16:9)')}
                </Label>
                <span className='text-muted-foreground flex items-center gap-1 text-xs'>
                  <Move className='size-3.5' />
                  {t('Drag directly on the canvas to position')}
                </span>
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

            <div className='order-2 space-y-4 lg:order-1 lg:col-start-1 lg:row-start-1 lg:max-h-[calc(100vh-16rem)] lg:overflow-y-auto lg:pr-1'>
            {/* Layout & Quick Position Presets */}
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1.5'>
                <Label>{t('Logo & Text Layout')}</Label>
                <Select
                  value={cfg.layout_mode}
                  onValueChange={(val) =>
                    update({
                      layout_mode: val as VideoWatermarkConfig['layout_mode'],
                    })
                  }
                >
                  <SelectTrigger>
                    <SelectValue>{layoutLabels[cfg.layout_mode]}</SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='right'>{t('Text right of logo')}</SelectItem>
                    <SelectItem value='left'>{t('Text left of logo')}</SelectItem>
                    <SelectItem value='below'>{t('Text below logo')}</SelectItem>
                    <SelectItem value='above'>{t('Text above logo')}</SelectItem>
                    <SelectItem value='independent'>
                      {t('Independent positions')}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              {cfg.layout_mode !== 'independent' && (
                <div className='space-y-1.5'>
                  <Label>{t('Quick Position')}</Label>
                  <div className='flex flex-wrap gap-1.5'>
                    {PRESETS.map((p) => (
                      <Button
                        key={p.id}
                        type='button'
                        size='sm'
                        variant={
                          Math.abs(cfg.group_x - p.x) <= 5 &&
                          Math.abs(cfg.group_y - p.y) <= 5
                            ? 'secondary'
                            : 'outline'
                        }
                        className='h-8 text-xs'
                        onClick={() => update({ group_x: p.x, group_y: p.y })}
                      >
                        {t(p.label)}
                      </Button>
                    ))}
                  </div>
                </div>
              )}
            </div>

            {/* Two-column Logo & Text controls */}
            <div className='grid gap-4 lg:grid-cols-2'>
              {/* Logo Card */}
              <div className='bg-muted/20 space-y-3 rounded-xl border p-3'>
                <div className='flex items-center justify-between gap-2'>
                  <Label className='text-sm font-semibold'>{t('Logo Watermark')}</Label>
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
                    {cfg.logo_url && (
                      <Button
                        type='button'
                        size='icon'
                        variant='ghost'
                        className='text-destructive hover:text-destructive size-8'
                        onClick={() => update({ logo_url: '' })}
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
                    onCheckedChange={(checked) => update({ logo_grayscale: checked })}
                  />
                </div>

                <div className='space-y-1'>
                  <div className='flex justify-between text-xs'>
                    <span>{t('Logo Size')}</span>
                    <span className='font-mono'>{cfg.logo_scale}%</span>
                  </div>
                  <input
                    type='range'
                    min={4}
                    max={45}
                    step={1}
                    value={cfg.logo_scale}
                    onChange={(e) => update({ logo_scale: Number(e.target.value) })}
                    className='w-full accent-primary'
                  />
                </div>

                <div className='space-y-1'>
                  <div className='flex justify-between text-xs'>
                    <span>{t('Logo Opacity')}</span>
                    <span className='font-mono'>
                      {Math.round(cfg.logo_opacity * 100)}%
                    </span>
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
                    className='w-full accent-primary'
                  />
                </div>

                <div className='space-y-1'>
                  <div className='flex justify-between text-xs'>
                    <span className='flex items-center gap-1'>
                      <RotateCw className='size-3' />
                      {t('Logo Rotation')}
                    </span>
                    <span className='font-mono'>{cfg.logo_rotation}°</span>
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
                    className='w-full accent-primary'
                  />
                </div>

                {cfg.layout_mode === 'independent' && (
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
                        onChange={(e) => update({ logo_x: Number(e.target.value) })}
                        className='w-full accent-primary'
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
                        onChange={(e) => update({ logo_y: Number(e.target.value) })}
                        className='w-full accent-primary'
                      />
                    </div>
                  </div>
                )}
              </div>

              {/* Text Card */}
              <div className='bg-muted/20 space-y-3 rounded-xl border p-3'>
                <Label className='text-sm font-semibold'>{t('Text Watermark')}</Label>
                <div className='space-y-1.5'>
                  <Textarea
                    rows={2}
                    value={cfg.text}
                    onChange={(e) => update({ text: e.target.value })}
                    placeholder={t('Enter single or multi-line watermark text...')}
                    className='text-xs'
                  />
                </div>

                <div className='flex items-center justify-between gap-3'>
                  <Label className='text-xs'>{t('Text Color')}</Label>
                  <Input
                    type='color'
                    value={cfg.text_color}
                    onChange={(e) => update({ text_color: e.target.value })}
                    className='h-7 w-12 cursor-pointer p-0.5'
                  />
                </div>

                <div className='flex items-center justify-between'>
                  <Label className='text-xs'>{t('Drop Shadow')}</Label>
                  <Switch
                    checked={cfg.text_shadow}
                    onCheckedChange={(checked) => update({ text_shadow: checked })}
                  />
                </div>

                <div className='space-y-1'>
                  <div className='flex justify-between text-xs'>
                    <span>{t('Font Size')}</span>
                    <span className='font-mono'>{cfg.text_font_size}px</span>
                  </div>
                  <input
                    type='range'
                    min={12}
                    max={64}
                    step={1}
                    value={cfg.text_font_size}
                    onChange={(e) =>
                      update({ text_font_size: Number(e.target.value) })
                    }
                    className='w-full accent-primary'
                  />
                </div>

                <div className='space-y-1'>
                  <div className='flex justify-between text-xs'>
                    <span>{t('Text Opacity')}</span>
                    <span className='font-mono'>
                      {Math.round(cfg.text_opacity * 100)}%
                    </span>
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
                    className='w-full accent-primary'
                  />
                </div>

                <div className='space-y-1'>
                  <div className='flex justify-between text-xs'>
                    <span className='flex items-center gap-1'>
                      <RotateCw className='size-3' />
                      {t('Text Rotation')}
                    </span>
                    <span className='font-mono'>{cfg.text_rotation}°</span>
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
                    className='w-full accent-primary'
                  />
                </div>

                {cfg.layout_mode === 'independent' && (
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
                        onChange={(e) => update({ text_x: Number(e.target.value) })}
                        className='w-full accent-primary'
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
                        onChange={(e) => update({ text_y: Number(e.target.value) })}
                        className='w-full accent-primary'
                      />
                    </div>
                  </div>
                )}
              </div>
            </div>

            {cfg.layout_mode !== 'independent' && (
              <div className='grid grid-cols-2 gap-4'>
                <div className='space-y-1'>
                  <div className='flex justify-between text-xs'>
                    <span>{t('Horizontal Position (X)')}</span>
                    <span className='font-mono'>{cfg.group_x}%</span>
                  </div>
                  <input
                    type='range'
                    min={0}
                    max={100}
                    value={cfg.group_x}
                    onChange={(e) => update({ group_x: Number(e.target.value) })}
                    className='w-full accent-primary'
                  />
                </div>
                <div className='space-y-1'>
                  <div className='flex justify-between text-xs'>
                    <span>{t('Vertical Position (Y)')}</span>
                    <span className='font-mono'>{cfg.group_y}%</span>
                  </div>
                  <input
                    type='range'
                    min={0}
                    max={100}
                    value={cfg.group_y}
                    onChange={(e) => update({ group_y: Number(e.target.value) })}
                    className='w-full accent-primary'
                  />
                </div>
              </div>
            )}

            {/* Exemption Selectors */}
            <div className='grid gap-4 sm:grid-cols-2'>
              <div className='space-y-1.5'>
                <Label>{t('Watermark-Free Models')}</Label>
                <MultiSelect
                  options={modelOptions}
                  selected={cfg.exempt_models}
                  onChange={(exempt_models) => update({ exempt_models })}
                  placeholder={t('Select models exempt from watermarking...')}
                  allowCreate
                />
                <p className='text-muted-foreground text-xs'>
                  {t('Videos generated with these models will not include a watermark.')}
                </p>
              </div>
              <div className='space-y-1.5'>
                <Label>{t('Watermark-Free User Groups')}</Label>
                <MultiSelect
                  options={groupOptions}
                  selected={cfg.exempt_groups}
                  onChange={(exempt_groups) => update({ exempt_groups })}
                  placeholder={t('Select user groups exempt from watermarking...')}
                  allowCreate
                />
                <p className='text-muted-foreground text-xs'>
                  {t('Users in these groups will receive clean videos without any watermark.')}
                </p>
              </div>
            </div>
            </div>
          </div>
        )}
      </div>
    </SettingsSection>
  )
}
