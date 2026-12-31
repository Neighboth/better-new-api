export type ModelNavigationTarget = 'playground' | 'studio'

export type NavigationModel = {
  try_target?: ModelNavigationTarget | ''
  model_name: string
  input_modalities?: readonly string[]
  output_modalities?: readonly string[]
}

export type ModuleVisibility = {
  playground: boolean
  studio: boolean
}

/**
 * Image/video generation models go to Studio only when that module is enabled.
 * Text and other chat-capable models go to Playground. A disabled target means
 * the caller renders no button rather than offering a route that redirects.
 */
export function resolveModelNavigationTarget(
  model: NavigationModel,
  modules: ModuleVisibility
): ModelNavigationTarget | null {
  const target = model.try_target
  if (target !== undefined) {
    if (target === 'studio' || target === 'playground') {
      return modules[target] ? target : null
    }
    return null
  }
  // Earlier pricing responses did not publish the configured destination.
  const outputs = new Set(
    (model.output_modalities ?? []).map((item) => item.toLowerCase())
  )
  const inputs = new Set(
    (model.input_modalities ?? []).map((item) => item.toLowerCase())
  )
  const isMediaGeneration = outputs.has('image') || outputs.has('video')

  if (isMediaGeneration) {
    return modules.studio ? 'studio' : null
  }

  const isChatModel =
    outputs.has('text') || inputs.has('text') || outputs.size === 0
  if (isChatModel && modules.playground) {
    return 'playground'
  }
  return null
}

export function modelNavigationPath(
  target: ModelNavigationTarget,
  modelName: string
) {
  const path = target === 'studio' ? '/studio' : '/playground'
  return { path, search: { model: modelName } } as const
}

export function withSelectedModel<TSearch extends Record<string, unknown>>(
  search: TSearch,
  modelName: string
): TSearch & { model: string } {
  return { ...search, model: modelName }
}

export function withoutSelectedModel<TSearch extends Record<string, unknown>>(
  search: TSearch
): Omit<TSearch, 'model'> {
  const { model: _model, ...filters } = search
  return filters
}
