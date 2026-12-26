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
import { FileText, Loader2, Pencil, Plus, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Textarea } from '@/components/ui/textarea'

import {
  adminCreateTicketTemplate,
  adminDeleteTicketTemplate,
  adminListTicketTemplates,
  adminUpdateTicketTemplate,
} from '../api'
import type { TicketReplyTemplate } from '../types'

export function TicketTemplatesPopover({
  onSelectTemplate,
}: {
  onSelectTemplate: (content: string) => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [templates, setTemplates] = useState<TicketReplyTemplate[]>([])
  const [editing, setEditing] = useState<TicketReplyTemplate | null>(null)
  const [creating, setCreating] = useState(false)
  const [title, setTitle] = useState('')
  const [content, setContent] = useState('')

  const fetchTemplates = useCallback(async () => {
    setLoading(true)
    try {
      const res = await adminListTicketTemplates()
      if (res.success && Array.isArray(res.data)) {
        setTemplates(res.data)
      }
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (open) {
      void fetchTemplates()
    }
  }, [open, fetchTemplates])

  const resetEditor = () => {
    setCreating(false)
    setEditing(null)
    setTitle('')
    setContent('')
  }

  const startCreate = () => {
    setEditing(null)
    setTitle('')
    setContent('')
    setCreating(true)
  }

  const startEdit = (tpl: TicketReplyTemplate, e: React.MouseEvent) => {
    e.stopPropagation()
    setCreating(false)
    setEditing(tpl)
    setTitle(tpl.title)
    setContent(tpl.content)
  }

  const handleSave = async () => {
    if (!title.trim() || !content.trim()) {
      toast.error(t('Please enter both template title and content'))
      return
    }
    setSaving(true)
    try {
      if (editing) {
        const res = await adminUpdateTicketTemplate(
          editing.id,
          title.trim(),
          content.trim()
        )
        if (res.success && res.data) {
          setTemplates((prev) =>
            prev.map((item) => (item.id === editing.id ? res.data : item))
          )
          toast.success(t('Template updated'))
          resetEditor()
        } else {
          toast.error(res.message || t('Failed to save template'))
        }
      } else {
        const res = await adminCreateTicketTemplate(
          title.trim(),
          content.trim()
        )
        if (res.success && res.data) {
          setTemplates((prev) => [res.data, ...prev])
          toast.success(t('Template created'))
          resetEditor()
        } else {
          toast.error(res.message || t('Failed to save template'))
        }
      }
    } finally {
      setSaving(false)
    }
  }

  const handleDelete = async (id: number, e: React.MouseEvent) => {
    e.stopPropagation()
    const res = await adminDeleteTicketTemplate(id)
    if (res.success) {
      setTemplates((prev) => prev.filter((item) => item.id !== id))
      toast.success(t('Template deleted'))
      if (editing?.id === id) {
        resetEditor()
      }
    } else {
      toast.error(res.message || t('Failed to delete template'))
    }
  }

  const isFormOpen = creating || Boolean(editing)

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) resetEditor()
      }}
    >
      <PopoverTrigger
        render={
          <Button
            type='button'
            variant='outline'
            size='sm'
            className='bg-background text-foreground hover:bg-muted border-border shadow-xs'
          />
        }
      >
        <FileText className='mr-1.5 h-3.5 w-3.5' />
        {t('Templates')}
      </PopoverTrigger>
      <PopoverContent align='end' className='w-80 p-3'>
        {isFormOpen ? (
          <div className='space-y-2.5'>
            <div className='text-xs font-semibold'>
              {editing ? t('Edit Template') : t('New Reply Template')}
            </div>
            <Input
              placeholder={t('Template title')}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              className='h-8 text-xs'
            />
            <Textarea
              placeholder={t('Template message content...')}
              value={content}
              onChange={(e) => setContent(e.target.value)}
              rows={4}
              className='resize-none text-xs'
            />
            <p className='text-muted-foreground text-[10px] leading-relaxed'>
              {t(
                'Placeholders: {username} username, {user_id} user ID, {email} email address, {ticket_id} ticket ID. They are filled when you insert the template into a reply.'
              )}
            </p>
            <div className='flex justify-end gap-2'>
              <Button
                type='button'
                variant='outline'
                size='sm'
                className='h-7 text-xs'
                onClick={resetEditor}
              >
                {t('Cancel')}
              </Button>
              <Button
                type='button'
                size='sm'
                className='h-7 text-xs'
                disabled={saving}
                onClick={() => void handleSave()}
              >
                {saving && <Loader2 className='mr-1 h-3 w-3 animate-spin' />}
                {t('Save')}
              </Button>
            </div>
          </div>
        ) : (
          <div className='space-y-2'>
            <div className='flex items-center justify-between border-b pb-2'>
              <span className='text-xs font-semibold'>
                {t('My Reply Templates')}
              </span>
              <Button
                type='button'
                variant='outline'
                size='sm'
                className='h-6 px-2 text-[11px]'
                onClick={startCreate}
              >
                <Plus className='mr-1 h-3 w-3' />
                {t('New')}
              </Button>
            </div>
            {loading && (
              <div className='flex items-center justify-center py-6'>
                <Loader2 className='text-muted-foreground h-4 w-4 animate-spin' />
              </div>
            )}
            {!loading && templates.length === 0 && (
              <div className='text-muted-foreground py-5 text-center text-xs'>
                {t('No personal reply templates yet.')}
              </div>
            )}
            {!loading && templates.length > 0 && (
              <div className='max-h-64 space-y-1.5 overflow-y-auto pr-0.5'>
                {templates.map((tpl) => (
                  <div
                    key={tpl.id}
                    role='button'
                    tabIndex={0}
                    onClick={() => {
                      onSelectTemplate(tpl.content)
                      setOpen(false)
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault()
                        onSelectTemplate(tpl.content)
                        setOpen(false)
                      }
                    }}
                    className='hover:bg-muted/70 group hover:border-border flex cursor-pointer items-start justify-between gap-2 rounded-md border border-transparent px-2 py-1.5 transition-colors'
                  >
                    <div className='min-w-0 flex-1'>
                      <div className='text-foreground truncate text-xs font-medium'>
                        {tpl.title}
                      </div>
                      <div className='text-muted-foreground mt-0.5 line-clamp-2 text-[11px] leading-snug'>
                        {tpl.content}
                      </div>
                    </div>
                    <div className='flex shrink-0 items-center gap-0.5 opacity-70 group-hover:opacity-100'>
                      <button
                        type='button'
                        title={t('Edit')}
                        onClick={(e) => startEdit(tpl, e)}
                        className='hover:bg-background text-foreground rounded p-1'
                      >
                        <Pencil className='h-3 w-3' />
                      </button>
                      <button
                        type='button'
                        title={t('Delete')}
                        onClick={(e) => void handleDelete(tpl.id, e)}
                        className='hover:bg-background text-foreground rounded p-1'
                      >
                        <Trash2 className='h-3 w-3' />
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}
