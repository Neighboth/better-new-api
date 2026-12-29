import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { useId, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import type { CombinedModelRow } from '../types'

interface CombinedModelEditorProps {
  value: CombinedModelRow[]
  onChange: (rows: CombinedModelRow[]) => void
  disabled?: boolean
  modelOptions?: string[]
  invalid?: boolean
}

export function CombinedModelEditor(props: CombinedModelEditorProps) {
  const { t } = useTranslation()
  const id = useId()
  const inputs = useRef(new Map<string, HTMLInputElement>())
  const [focusAfterMove, setFocusAfterMove] = useState<string>()

  useLayoutEffect(() => {
    if (focusAfterMove) {
      inputs.current.get(focusAfterMove)?.focus()
      setFocusAfterMove(undefined)
    }
  }, [focusAfterMove])

  function updateRow(index: number, patch: Partial<CombinedModelRow>) {
    props.onChange(
      props.value.map((row, i) => (i === index ? { ...row, ...patch } : row))
    )
  }

  function moveVariant(rowIndex: number, index: number, offset: number) {
    const variants = [...props.value[rowIndex].variants]
    const target = index + offset
    if (target < 0 || target >= variants.length) return
    ;[variants[index], variants[target]] = [variants[target], variants[index]]
    updateRow(rowIndex, { variants })
    setFocusAfterMove(variants[target].editor_id)
  }

  return (
    <fieldset disabled={props.disabled} className='min-w-0 space-y-4'>
      <legend className='mb-2 text-sm font-medium'>
        {t('Combined models')}
      </legend>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Publish one model ID with ordered variants. Only variants that fit the input plus requested output are tried; 0 means no variant limit. The channel context limit still applies.'
        )}
      </p>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Each eligible variant tries distinct enabled keys before the next variant, then other channels for this ID, then relay fallback. Billing and API key model access use the combined ID; personal blocks, membership rules and quotas also apply to variants.'
        )}
      </p>
      <datalist id={`${id}-models`}>
        {[...new Set(props.modelOptions ?? [])].map((model) => (
          <option key={model} value={model} />
        ))}
      </datalist>
      {props.value.length === 0 && (
        <p className='text-muted-foreground text-sm'>
          {t('No combined models configured.')}
        </p>
      )}
      {props.value.map((row, rowIndex) => (
        <fieldset
          key={row.editor_id}
          className='min-w-0 space-y-3 rounded-lg border p-3'
        >
          <legend className='max-w-full px-1 text-sm break-all'>
            {t('Combined model {{index}}', { index: rowIndex + 1 })}
          </legend>
          <div className='flex items-end gap-2'>
            <div className='min-w-0 flex-1 space-y-2'>
              <Label htmlFor={`${id}-${rowIndex}-alias`}>
                {t('Combined model ID')}
              </Label>
              <Input
                id={`${id}-${rowIndex}-alias`}
                value={row.alias}
                aria-invalid={props.invalid || undefined}
                onChange={(event) =>
                  updateRow(rowIndex, { alias: event.target.value })
                }
                placeholder='deepseek-v4.1'
              />
            </div>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              aria-label={t('Remove combined model {{index}}', {
                index: rowIndex + 1,
              })}
              onClick={() =>
                props.onChange(props.value.filter((_, i) => i !== rowIndex))
              }
            >
              <Trash2 className='size-4' aria-hidden='true' />
            </Button>
          </div>
          <div className='flex items-center gap-2'>
            <Switch
              id={`${id}-${rowIndex}-show`}
              checked={row.show_variants || false}
              disabled={props.disabled}
              onCheckedChange={(checked) =>
                updateRow(rowIndex, { show_variants: checked })
              }
            />
            <Label htmlFor={`${id}-${rowIndex}-show`}>
              {t('Also publish variants as separate models')}
            </Label>
          </div>
          <ol className='space-y-3'>
            {row.variants.map((variant, index) => (
              <li
                key={variant.editor_id}
                className='space-y-2 rounded-md border p-2'
              >
                <div className='grid min-w-0 gap-3 sm:grid-cols-2'>
                  <div className='min-w-0 space-y-2'>
                    <Label htmlFor={`${id}-${rowIndex}-${index}-model`}>
                      {t('Variant {{index}} model ID', { index: index + 1 })}
                    </Label>
                    <Input
                      ref={(element) => {
                        if (!variant.editor_id) return
                        if (element) {
                          inputs.current.set(variant.editor_id, element)
                        } else {
                          inputs.current.delete(variant.editor_id)
                        }
                      }}
                      id={`${id}-${rowIndex}-${index}-model`}
                      list={`${id}-models`}
                      value={variant.model}
                      aria-invalid={props.invalid || undefined}
                      onChange={(event) =>
                        updateRow(rowIndex, {
                          variants: row.variants.map((v, i) =>
                            i === index
                              ? { ...v, model: event.target.value }
                              : v
                          ),
                        })
                      }
                    />
                  </div>
                  <div className='min-w-0 space-y-2'>
                    <Label htmlFor={`${id}-${rowIndex}-${index}-context`}>
                      {t('Variant {{index}} context limit', {
                        index: index + 1,
                      })}
                    </Label>
                    <Input
                      id={`${id}-${rowIndex}-${index}-context`}
                      type='number'
                      min={0}
                      max={2147483647}
                      step={1}
                      value={variant.max_context_tokens ?? 0}
                      aria-invalid={props.invalid || undefined}
                      onChange={(event) =>
                        updateRow(rowIndex, {
                          variants: row.variants.map((v, i) =>
                            i === index
                              ? {
                                  ...v,
                                  max_context_tokens: Number(
                                    event.target.value
                                  ),
                                }
                              : v
                          ),
                        })
                      }
                    />
                  </div>
                </div>
                <div className='flex flex-wrap justify-end gap-1'>
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon-sm'
                    disabled={index === 0}
                    aria-label={t('Move variant {{index}} up', {
                      index: index + 1,
                    })}
                    onClick={() => moveVariant(rowIndex, index, -1)}
                  >
                    <ArrowUp className='size-4' aria-hidden='true' />
                  </Button>
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon-sm'
                    disabled={index === row.variants.length - 1}
                    aria-label={t('Move variant {{index}} down', {
                      index: index + 1,
                    })}
                    onClick={() => moveVariant(rowIndex, index, 1)}
                  >
                    <ArrowDown className='size-4' aria-hidden='true' />
                  </Button>
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon-sm'
                    aria-label={t('Remove variant {{index}}', {
                      index: index + 1,
                    })}
                    onClick={() =>
                      updateRow(rowIndex, {
                        variants: row.variants.filter((_, i) => i !== index),
                      })
                    }
                  >
                    <Trash2 className='size-4' aria-hidden='true' />
                  </Button>
                </div>
              </li>
            ))}
          </ol>
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={row.variants.length >= 16}
            onClick={() =>
              updateRow(rowIndex, {
                variants: [
                  ...row.variants,
                  {
                    editor_id: crypto.randomUUID(),
                    model: '',
                    max_context_tokens: 0,
                  },
                ],
              })
            }
          >
            <Plus className='mr-2 size-4' aria-hidden='true' />
            {t('Add variant')}
          </Button>
        </fieldset>
      ))}
      <Button
        type='button'
        variant='outline'
        size='sm'
        disabled={props.value.length >= 64}
        onClick={() =>
          props.onChange([
            ...props.value,
            {
              editor_id: crypto.randomUUID(),
              alias: '',
              show_variants: false,
              variants: [
                {
                  editor_id: crypto.randomUUID(),
                  model: '',
                  max_context_tokens: 0,
                },
              ],
            },
          ])
        }
      >
        <Plus className='mr-2 size-4' aria-hidden='true' />
        {t('Add combined model')}
      </Button>
    </fieldset>
  )
}
