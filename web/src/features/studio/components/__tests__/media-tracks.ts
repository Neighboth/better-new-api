// jsdom's track lists lack the EventTarget methods observed by Video.js.
export function mockMediaTracks() {
  const media = HTMLMediaElement.prototype
  const tracks = ['audioTracks', 'videoTracks']
  const descriptors = Object.getOwnPropertyDescriptors(media)
  for (const key of tracks) {
    Object.defineProperty(media, key, {
      configurable: true,
      value: Object.assign(new EventTarget(), {
        length: 0,
        [Symbol.iterator]: Array.prototype.values,
      }),
    })
  }
  return () => {
    for (const key of tracks) {
      if (descriptors[key]) Object.defineProperty(media, key, descriptors[key])
      else Reflect.deleteProperty(media, key)
    }
  }
}
