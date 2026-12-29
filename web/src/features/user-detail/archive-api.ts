import axios from 'axios'

import { api } from '@/lib/api'

export type UserArchiveFormat = 'zip' | 'tar' | 'tar.gz'

export class UserArchiveError extends Error {
  constructor(public readonly code: string = 'USER_ARCHIVE_FAILED') {
    super('User archive download failed')
    this.name = 'UserArchiveError'
  }
}

export async function downloadUserArchive(
  userId: number,
  format: UserArchiveFormat,
  signal: AbortSignal
): Promise<Blob> {
  try {
    const response = await api.get<Blob>(`/api/user/${userId}/archive`, {
      params: { format },
      responseType: 'blob',
      signal,
      timeout: 25 * 60 * 1000,
      disableDuplicate: true,
      skipErrorHandler: true,
      skipBusinessError: true,
    })
    const expectedType = {
      zip: 'application/zip',
      tar: 'application/x-tar',
      'tar.gz': 'application/gzip',
    }[format]
    const contentType = String(response.headers['content-type'] ?? '')
      .split(';')[0]
      .trim()
    if (
      !(response.data instanceof Blob) ||
      response.data.size === 0 ||
      contentType !== expectedType
    ) {
      throw new UserArchiveError()
    }
    return response.data
  } catch (error) {
    if (axios.isCancel(error) || signal.aborted) throw error
    if (!axios.isAxiosError(error)) throw new UserArchiveError()
    let data: unknown = error.response?.data
    if (data instanceof Blob) {
      // Error envelopes are tiny; never decode an archive or unbounded HTML.
      if (data.size > 64 * 1024) throw new UserArchiveError()
      try {
        data = JSON.parse(await data.text())
      } catch {
        throw new UserArchiveError()
      }
    }
    if (
      data &&
      typeof data === 'object' &&
      'code' in data &&
      typeof data.code === 'string'
    ) {
      throw new UserArchiveError(data.code)
    }
    if (error.response?.status === 401 || error.response?.status === 403) {
      throw new UserArchiveError('USER_ARCHIVE_FORBIDDEN')
    }
    throw new UserArchiveError()
  }
}
