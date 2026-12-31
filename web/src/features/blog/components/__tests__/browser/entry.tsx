import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18n from 'i18next'
import { createRoot } from 'react-dom/client'
import { initReactI18next } from 'react-i18next'

import { BlogMarkdown } from '../../blog-markdown'

// Deliberately uses the production parser, component and API client. Only the
// page shell and published post data are supplied by the local TLS fixture.
await i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  resources: { en: { translation: {} } },
  interpolation: { escapeValue: false },
})
const response = await fetch('/fixture/post')
const post: { content: string; id: number } = await response.json()
const root = document.getElementById('root')
if (!root) {
  throw new Error('Fixture root is missing')
}
createRoot(root).render(
  <QueryClientProvider client={new QueryClient()}>
    <h1>Blog server-mode acceptance</h1>
    <BlogMarkdown content={post.content} postId={post.id} locale='en' />
  </QueryClientProvider>
)
