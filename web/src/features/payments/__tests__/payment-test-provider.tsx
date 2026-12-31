import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import type { ReactNode } from 'react'

export function PaymentTestProvider(props: {
  client: QueryClient
  children: ReactNode
}) {
  return (
    <QueryClientProvider client={props.client}>
      {props.children}
    </QueryClientProvider>
  )
}
