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
