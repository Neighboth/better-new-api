import { useNavigate, useSearch } from '@tanstack/react-router'
import { useCallback, useEffect, useState } from 'react'

import {
  withoutSelectedModel,
  withSelectedModel,
} from '../lib/model-navigation'

/** Keep catalog filters and scroll position when opening a model overlay. */
export function useModelDetailsNavigation() {
  const navigate = useNavigate({ from: '/pricing/' })
  const search = useSearch({ from: '/pricing/' })
  const [selectedModelName, setSelectedModelName] = useState<string | null>(
    search.model ?? null
  )

  useEffect(() => {
    setSelectedModelName(search.model ?? null)
  }, [search.model])

  const handleModelClick = useCallback(
    (modelName: string) => {
      setSelectedModelName(modelName)
      void navigate({
        to: '/pricing',
        search: (prev) => withSelectedModel(prev, modelName),
        resetScroll: false,
      })
    },
    [navigate]
  )

  const handleDrawerOpenChange = useCallback(
    (open: boolean) => {
      if (open) return
      setSelectedModelName(null)
      void navigate({
        to: '/pricing',
        search: (prev) => withoutSelectedModel(prev),
        resetScroll: false,
      })
    },
    [navigate]
  )

  return { selectedModelName, handleModelClick, handleDrawerOpenChange }
}
