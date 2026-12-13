export function getVideoFrameAspectRatio(
  width?: number,
  height?: number
): string {
  if (
    width === undefined ||
    height === undefined ||
    !Number.isFinite(width) ||
    !Number.isFinite(height) ||
    width <= 0 ||
    height <= 0
  ) {
    return '16 / 9'
  }

  return `${width} / ${height}`
}

/** Largest undistorted frame inside the actual available player area. */
export function fitVideoFrame(
  availableWidth: number,
  availableHeight: number,
  mediaWidth?: number,
  mediaHeight?: number
): { width: number; height: number } {
  if (
    !Number.isFinite(availableWidth) ||
    !Number.isFinite(availableHeight) ||
    availableWidth <= 0 ||
    availableHeight <= 0
  ) {
    return { width: 0, height: 0 }
  }
  let ratio = 16 / 9
  if (
    mediaWidth &&
    mediaHeight &&
    Number.isFinite(mediaWidth) &&
    Number.isFinite(mediaHeight) &&
    mediaWidth > 0 &&
    mediaHeight > 0
  ) {
    ratio = mediaWidth / mediaHeight
  }
  const width = Math.min(availableWidth, availableHeight * ratio)
  return { width, height: width / ratio }
}
