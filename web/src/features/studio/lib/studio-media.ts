/** The edit source and each reference modality are separate roles. Adding a
 * reference must never replace an already selected source video. */
export function partitionStudioMediaFiles(
  files: File[],
  hasAttachedSource: boolean
) {
  const images = files.filter((file) => file.type.startsWith('image/'))
  const audios = files.filter((file) => file.type.startsWith('audio/'))
  const videos = files.filter((file) => file.type.startsWith('video/'))
  if (
    !hasAttachedSource &&
    files.length === 1 &&
    (images.length === 1 || videos.length === 1)
  ) {
    const source = images[0] ?? videos[0]
    return {
      images: [],
      audios,
      videos: [],
      source,
      sourceType: images.length === 1 ? ('image' as const) : ('video' as const),
    }
  }

  const source = hasAttachedSource ? undefined : videos.shift()
  return {
    images,
    audios,
    videos,
    source,
    sourceType: source ? ('video' as const) : undefined,
  }
}
