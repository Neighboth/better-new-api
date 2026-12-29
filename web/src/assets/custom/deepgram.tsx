/*
Copyright (C) 2023-2026 QuantumNous
This program is free software licensed under the GNU Affero General Public License.
*/
export function IconDeepgram({ size = 20 }: { size?: number }) {
  return (
    <img
      src='/channel-icons/deepgram.svg'
      alt='DeepGram'
      width={size}
      height={size}
      style={{ width: size, height: size, objectFit: 'contain', borderRadius: 4 }}
    />
  )
}
